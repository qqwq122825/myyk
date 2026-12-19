package wire

import (
	"bytes"
	"testing"
)

func FuzzWire(f *testing.F) {
	f.Add([]byte("echo\nhi"))
	f.Add([]byte("\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		v, err := Parse(b)
		if err != nil {
			return
		}
		p, err := v.AppendTo(nil)
		if err != nil || !bytes.Equal(p, b) {
			t.Fatal("lossy encoding")
		}
	})
}
