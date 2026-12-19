// Package object stores small immutable archive chunks, separately from console data.
// Share a Store per private root. Keys are logical names, never filesystem paths.
package object

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

const Schema = `CREATE TABLE yk_objects(
 key text PRIMARY KEY, value bytea NOT NULL, created timestamptz NOT NULL DEFAULT now());
 CREATE INDEX yk_objects_age ON yk_objects(created);`
const MaxSize = 8 << 20

type Info struct {
	Size    int64
	Created time.Time
}
type Ticket func(context.Context) ([]byte, error)
type Store interface {
	Put(context.Context, string, []byte) error
	Get(context.Context, string) ([]byte, error)
	Stat(context.Context, string) (Info, error)
	Delete(context.Context, string) error
	Grant(string, time.Duration) (Ticket, error)
	Sweep(context.Context, string, time.Time, int) (int, error)
	Usage(context.Context) (int64, error)
}
type Bucket struct {
	pg     *pgxpool.Pool
	root   *os.Root
	mu     sync.Mutex
	failed prometheus.Counter
	usage  prometheus.Gauge
}

func Local(root *os.Root) *Bucket     { return &Bucket{root: root} }
func Shared(pg *pgxpool.Pool) *Bucket { return &Bucket{pg: pg} }
func (b *Bucket) Register(r prometheus.Registerer) {
	b.failed, b.usage = registerMetrics(r)
}
func registerMetrics(r prometheus.Registerer) (prometheus.Counter, prometheus.Gauge) {
	failed := prometheus.NewCounter(prometheus.CounterOpts{Name: "yk_object_write_failures_total", Help: "Failed object writes."})
	usage := prometheus.NewGauge(prometheus.GaugeOpts{Name: "yk_object_bytes", Help: "Bytes at last usage scan."})
	r.MustRegister(failed, usage)
	return failed, usage
}
func valid(k string) bool {
	return len(k) > 0 && len(k) <= 120 && utf8.ValidString(k) && !strings.ContainsRune(k, 0)
}
func file(k string) string { return "o-" + hex.EncodeToString([]byte(k)) }

var ErrExists = errors.New("key already contains different bytes")

func (b *Bucket) Put(ctx context.Context, k string, data []byte) (err error) {
	defer func() {
		if err != nil && b.failed != nil {
			b.failed.Inc()
		}
	}()
	if err = ctx.Err(); err != nil {
		return err
	}
	if !valid(k) || len(data) > MaxSize {
		return fs.ErrInvalid
	}
	if data == nil {
		data = []byte{}
	}
	if b.pg != nil {
		tag, e := b.pg.Exec(ctx, "INSERT INTO yk_objects(key,value) VALUES($1,$2) ON CONFLICT DO NOTHING", k, data)
		if e != nil || tag.RowsAffected() == 1 {
			return e
		}
		return b.same(ctx, k, data)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	tmp := "tmp-" + uuid.NewString()
	f, err := b.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer b.root.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = b.root.Link(tmp, file(k)); errors.Is(err, fs.ErrExist) {
		if err = b.same(ctx, k, data); err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	dir, err := b.root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func (b *Bucket) same(ctx context.Context, k string, data []byte) error {
	old, err := b.Get(ctx, k)
	if err != nil {
		return err
	}
	if !bytes.Equal(old, data) {
		return ErrExists
	}
	return nil
}
func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fs.ErrNotExist
	}
	return err
}
func (b *Bucket) Get(ctx context.Context, k string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !valid(k) {
		return nil, fs.ErrInvalid
	}
	if b.pg != nil {
		var data []byte
		err := b.pg.QueryRow(ctx, "SELECT value FROM yk_objects WHERE key=$1", k).Scan(&data)
		return data, missing(err)
	}
	return b.root.ReadFile(file(k))
}
func (b *Bucket) Stat(ctx context.Context, k string) (Info, error) {
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	if !valid(k) {
		return Info{}, fs.ErrInvalid
	}
	if b.pg != nil {
		var v Info
		err := b.pg.QueryRow(ctx, "SELECT octet_length(value),created FROM yk_objects WHERE key=$1", k).Scan(&v.Size, &v.Created)
		return v, missing(err)
	}
	f, err := b.root.Stat(file(k))
	if err != nil {
		return Info{}, err
	}
	return Info{f.Size(), f.ModTime()}, nil
}
func (b *Bucket) Delete(ctx context.Context, k string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !valid(k) {
		return fs.ErrInvalid
	}
	if b.pg != nil {
		_, err := b.pg.Exec(ctx, "DELETE FROM yk_objects WHERE key=$1", k)
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	err := b.root.Remove(file(k))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// A bounded in-process read capability, not an HTTP URL or a bearer token.
func (b *Bucket) Grant(k string, ttl time.Duration) (Ticket, error) { return grant(b, k, ttl) }
func grant(b Store, k string, ttl time.Duration) (Ticket, error) {
	if !valid(k) || ttl <= 0 || ttl > time.Hour {
		return nil, fs.ErrInvalid
	}
	deadline := time.Now().Add(ttl)
	return func(ctx context.Context) ([]byte, error) {
		if !time.Now().Before(deadline) {
			return nil, fs.ErrPermission
		}
		return b.Get(ctx, k)
	}, nil
}
func (b *Bucket) walk(ctx context.Context, visit func(string, fs.FileInfo) error) error {
	dir, err := b.root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		list, err := dir.ReadDir(128)
		for _, entry := range list {
			raw, ok := strings.CutPrefix(entry.Name(), "o-")
			if !ok || !entry.Type().IsRegular() {
				continue
			}
			key, e := hex.DecodeString(raw)
			if e != nil || !valid(string(key)) {
				continue
			}
			info, e := entry.Info()
			if e != nil {
				return e
			}
			if e = visit(string(key), info); e != nil {
				return e
			}
		}
		if len(list) == 0 && err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
func (b *Bucket) Sweep(ctx context.Context, prefix string, before time.Time, limit int) (int, error) {
	if !valid(prefix) || limit < 1 || limit > 10000 {
		return 0, fs.ErrInvalid
	}
	if b.pg != nil {
		tag, err := b.pg.Exec(ctx, `DELETE FROM yk_objects WHERE key IN (
   SELECT key FROM yk_objects WHERE starts_with(key,$1) AND created<$2 ORDER BY created LIMIT $3 FOR UPDATE SKIP LOCKED)`, prefix, before, limit)
		return int(tag.RowsAffected()), err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	err := b.walk(ctx, func(k string, info fs.FileInfo) error {
		if !strings.HasPrefix(k, prefix) || !info.ModTime().Before(before) {
			return nil
		}
		if err := b.root.Remove(file(k)); err != nil {
			return err
		}
		n++
		if n == limit {
			return fs.SkipAll
		}
		return nil
	})
	if errors.Is(err, fs.SkipAll) {
		err = nil
	}
	return n, err
}
func (b *Bucket) Usage(ctx context.Context) (int64, error) {
	var n int64
	var err error
	if b.pg != nil {
		err = b.pg.QueryRow(ctx, "SELECT coalesce(sum(octet_length(value)),0) FROM yk_objects").Scan(&n)
	} else {
		b.mu.Lock()
		defer b.mu.Unlock()
		err = b.walk(ctx, func(_ string, i fs.FileInfo) error { n += i.Size(); return nil })
	}
	if err == nil && b.usage != nil {
		b.usage.Set(float64(n))
	}
	return n, err
}
