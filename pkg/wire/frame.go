// Package wire defines a small binary envelope: name, newline, opaque payload.
package wire

import (
	"bytes"
	"errors"
)

const MaxSize = 4096

var ErrFrame = errors.New("invalid frame")

type Frame struct {
	Command string
	Payload []byte
}

func Valid(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for i := range name {
		if name[i] < '!' || name[i] > '~' {
			return false
		}
	}
	return true
}

// Parse borrows the input for Payload; copy it before retaining a frame.
func Parse(data []byte) (Frame, error) {
	name, p, ok := bytes.Cut(data, []byte{'\n'})
	if !ok || len(data) > MaxSize || !Valid(string(name)) {
		return Frame{}, ErrFrame
	}
	return Frame{string(name), p}, nil
}

func (f Frame) AppendTo(dst []byte) ([]byte, error) {
	if !Valid(f.Command) || len(f.Payload) > MaxSize-1-len(f.Command) {
		return dst, ErrFrame
	}
	dst = append(dst, f.Command...)
	dst = append(dst, '\n')
	return append(dst, f.Payload...), nil
}
