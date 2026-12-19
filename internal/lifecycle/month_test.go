package lifecycle

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"testing"
	"time"
	"ykgo.local/core/internal/object"
	"ykgo.local/core/internal/testdb"
)

func TestThreeMonths(t *testing.T) {
	pg, _ := testdb.Open(t, Schema+object.Schema+`CREATE TABLE demo(ts timestamptz,k int) PARTITION BY RANGE(ts);
 CREATE TABLE totals(m date PRIMARY KEY,n bigint);`)
	ctx := t.Context()
	p := Plan{PG: pg, Parent: "demo", KeepMonths: 2, Archive: object.Shared(pg)}
	now := time.Date(2026, 3, 31, 13, 0, 0, 0, time.UTC)
	for i := -2; i <= 0; i++ {
		m := month(now).AddDate(0, i, 0)
		if err := p.Ensure(ctx, m); err != nil {
			t.Fatal(err)
		}
		if _, err := pg.Exec(ctx, "INSERT INTO demo VALUES($1,$2)", m, i); err != nil {
			t.Fatal(err)
		}
	}
	p.Aggregate = func(context.Context, pgx.Tx, string, time.Time) error { return context.Canceled }
	if err := p.Advance(ctx, now); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var n int
	if err := pg.QueryRow(ctx, "SELECT count(*) FROM demo_202601").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	p.Aggregate = func(ctx context.Context, tx pgx.Tx, table string, m time.Time) error {
		_, err := tx.Exec(ctx, "INSERT INTO totals SELECT $1,count(*) FROM "+table, m)
		return err
	}
	for range 2 {
		if err := p.Advance(ctx, now); err != nil {
			t.Fatal(err)
		}
	}
	var ok bool
	err := pg.QueryRow(ctx, `SELECT to_regclass('demo_202604') IS NOT NULL AND to_regclass('demo_202601') IS NULL
 AND (SELECT sum(n) FROM totals)=1 AND (SELECT count(*) FROM demo)=2
 AND (SELECT count(*) FROM yk_objects)=1 AND (SELECT count(*) FROM yk_partitions WHERE state='archived' AND rows=1)=1`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal(err, ok)
	}
	t.Log("Jan preserved on cancellation, archived once; Feb/Mar live; Apr created")
}
