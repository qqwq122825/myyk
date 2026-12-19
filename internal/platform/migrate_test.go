package platform

import (
	"fmt"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/store"
)

type migrationFixture struct {
	module.Module
	name string
	list []module.Migration
}

func (m migrationFixture) Name() string                   { return m.name }
func (m migrationFixture) Migrations() []module.Migration { return m.list }

func TestMigrationPlan(t *testing.T) {
	files := fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}}
	a := migrationFixture{name: "a", list: []module.Migration{{Version: "001.sql", SQL: "SELECT 2"}}}
	b := a
	b.name = "b"
	plan, err := migrationPlan(files, []module.Module{a, b})
	if err != nil || len(plan) != 3 || plan[0].Version != "001.sql" || plan[1].Version != "a/001.sql" || plan[2].Version != "b/001.sql" {
		t.Fatal(plan, err)
	}
	if _, err := migrationPlan(files, []module.Module{a, a}); err == nil {
		t.Fatal("duplicate accepted")
	}
}

// Only run against a disposable development database explicitly supplied by the tester.
func TestMigrationTransaction(t *testing.T) {
	dsn := os.Getenv("YK_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("requires disposable YK_TEST_POSTGRES")
	}
	ctx := t.Context()
	schema := fmt.Sprintf("yk_test_%d", time.Now().UnixNano())
	s, err := store.Open(ctx, dsn, "", schema)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	defer func() {
		tx, err := s.DB.Begin(ctx)
		if err != nil {
			t.Error(err)
			return
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
			t.Error(err)
			return
		}
		if err = tx.Commit(ctx); err != nil {
			t.Error(err)
		}
	}()
	files := fstest.MapFS{"001.sql": {Data: []byte("CREATE TABLE marks (n integer)")}}
	m := migrationFixture{name: "fixture", list: []module.Migration{{Version: "001.sql", SQL: "INSERT INTO marks VALUES (1)"}}}
	for range 2 {
		if err = Migrate(ctx, s, files, m); err != nil {
			t.Fatal(err)
		}
	}
	m.list = append(m.list, module.Migration{Version: "002.sql", SQL: "INSERT INTO marks VALUES (2)"}, module.Migration{Version: "003.sql", SQL: "SELECT 1/0"})
	if err = Migrate(ctx, s, files, m); err == nil {
		t.Fatal("expected migration error")
	}
	var rows, versions int
	if err = s.DB.QueryRow(ctx, "SELECT (SELECT count(*) FROM marks), (SELECT count(*) FROM schema_migrations)").Scan(&rows, &versions); err != nil || rows != 1 || versions != 2 {
		t.Fatal(rows, versions, err)
	}
	t.Logf("after replay and failed migration: rows=%d versions=%d", rows, versions)
}
