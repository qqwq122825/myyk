// Package testdb creates an isolated schema only on the explicitly selected test DB.
package testdb

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
	"testing"
	"time"
	"ykgo.local/core/internal/store"
)

func Open(t *testing.T, ddl string) (*pgxpool.Pool, string) {
	t.Helper()
	dsn := os.Getenv("YK_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("requires a disposable YK_TEST_POSTGRES")
	}
	schema := "yk_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	s, err := store.Open(t.Context(), dsn, "", schema)
	if err != nil {
		t.Fatal(err)
	}
	pg := s.DB.(*pgxpool.Pool)
	t.Cleanup(func() {
		defer pg.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pg.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	if _, err := pg.Exec(t.Context(), "CREATE SCHEMA "+schema+";"+ddl); err != nil {
		t.Fatal(err)
	}
	return pg, schema
}
