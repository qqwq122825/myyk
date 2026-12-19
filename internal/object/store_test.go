package object

import (
	"errors"
	"io/fs"
	"os"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"ykgo.local/core/internal/testdb"
)

func TestStore(t *testing.T) {
	t.Run("root", func(t *testing.T) {
		r, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		b := Local(r)
		exercise(t, b, b)
	})
	t.Run("shared", func(t *testing.T) {
		pg, _ := testdb.Open(t, Schema)
		exercise(t, Shared(pg), Shared(pg))
	})
}
func exercise(t *testing.T, b interface {
	Store
	Register(prometheus.Registerer)
}, reader Store) {
	b.Register(prometheus.NewRegistry())
	ctx := t.Context()
	for range 2 {
		if err := b.Put(ctx, "a/k", []byte("abc")); err != nil {
			t.Fatal(err)
		}
	}
	if !errors.Is(b.Put(ctx, "a/k", nil), ErrExists) {
		t.Fatal("overwrite")
	}
	if s, err := reader.Stat(ctx, "a/k"); err != nil || s.Size != 3 {
		t.Fatal(s, err)
	}
	ticket, err := reader.Grant("a/k", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := ticket(ctx); err != nil || string(v) != "abc" {
		t.Fatal(err)
	}
	expire, _ := reader.Grant("a/k", time.Millisecond)
	time.Sleep(2 * time.Millisecond)
	if _, err := expire(ctx); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if err := b.Put(ctx, "b/k", []byte("12")); err != nil {
		t.Fatal(err)
	}
	if n, err := b.Usage(ctx); err != nil || n != 5 {
		t.Fatal(n, err)
	}
	if n, err := b.Sweep(ctx, "a/", time.Now().Add(time.Second), 1); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := reader.Get(ctx, "a/k"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if n, err := b.Usage(ctx); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	for range 2 {
		if err := b.Delete(ctx, "b/k"); err != nil {
			t.Fatal(err)
		}
	}
}
