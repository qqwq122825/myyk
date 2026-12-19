package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"

	"github.com/gobwas/ws"
	"github.com/gorilla/websocket"
)

// Only built-in local echo routes are valid targets. Never accept arbitrary URLs.
type profile struct {
	path  string
	op    int
	limit int
}

var profiles = map[string]profile{
	"wire":         {"/ws", 2, 4096},
	"text":         {"/echo/ws", 1, 64 << 10},
	"binary":       {"/echo/ws", 2, 64 << 10},
	"large-text":   {"/echo/large", 1, 1 << 20},
	"large-binary": {"/echo/large", 2, 1 << 20},
}

func headerSize(n int) int {
	switch {
	case n < 126:
		return 6
	case n <= 65535:
		return 8
	default:
		return 14
	}
}

func number(b []byte, id, seq int) {
	var raw [16]byte
	binary.BigEndian.PutUint64(raw[:], uint64(id))
	binary.BigEndian.PutUint64(raw[8:], uint64(seq))
	hex.Encode(b[:32], raw[:])
}

// Each independent frame has a fresh mask. One Write per burst, not one
// logical message and not necessarily one TCP segment.
func encode(dst, data []byte, op int) {
	h := headerSize(len(data))
	dst[0] = 0x80 | byte(op)
	switch h {
	case 6:
		dst[1] = 0x80 | byte(len(data))
	case 8:
		dst[1] = 0xfe
		binary.BigEndian.PutUint16(dst[2:], uint16(len(data)))
	case 14:
		dst[1] = 0xff
		binary.BigEndian.PutUint64(dst[2:], uint64(len(data)))
	}
	var mask [4]byte
	rand.Read(mask[:])
	copy(dst[h-4:h], mask[:])
	copy(dst[h:], data)
	ws.Cipher(dst[h:], mask, 0)
}

func verify(c *websocket.Conn, op int, data, scratch []byte) error {
	got, r, err := c.NextReader()
	if err != nil {
		return err
	}
	if got != op {
		return errors.New("unexpected opcode")
	}
	if _, err = io.ReadFull(r, scratch); err != nil {
		return err
	}
	if !bytes.Equal(scratch, data) {
		return errors.New("echo mismatch")
	}
	var extra [1]byte
	if n, err := r.Read(extra[:]); n != 0 || err != io.EOF {
		return errors.New("unexpected echo length")
	}
	return nil
}
