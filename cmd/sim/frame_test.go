package main

import (
	"bytes"
	"github.com/gobwas/ws"
	"testing"
)

func TestEncode(t *testing.T) {
	for _, n := range []int{32, 125, 126, 1024, 65535, 65536, 1 << 20} {
		for _, op := range []int{1, 2} {
			data := bytes.Repeat([]byte("x"), n)
			number(data, 147, 9527)
			b := make([]byte, n+headerSize(n))
			encode(b, data, op)
			frame, err := ws.ReadFrame(bytes.NewReader(b))
			if err != nil || !frame.Header.Masked || int(frame.Header.OpCode) != op || !frame.Header.Fin {
				t.Fatal(n, err)
			}
			ws.Cipher(frame.Payload, frame.Header.Mask, 0)
			if !bytes.Equal(frame.Payload, data) {
				t.Fatal(n)
			}
		}
	}
}
