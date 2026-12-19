package platform

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"ykgo.local/core/internal/lifecycle"
	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/object"
	"ykgo.local/core/internal/store"
	"ykgo.local/core/internal/task"
)

var versionName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]*$")

// Existing filenames remain unchanged. A slash cannot occur in a root SQL filename.
func migrationPlan(files fs.FS, mods []module.Module) ([]module.Migration, error) {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, errors.New("missing migrations")
	}
	var plan []module.Migration
	for _, name := range names {
		sql, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		plan = append(plan, module.Migration{Version: name, SQL: string(sql)})
	}
	seen := map[string]bool{}
	for _, m := range mods {
		for _, migration := range m.Migrations() {
			key := m.Name() + "/" + migration.Version
			if !versionName.MatchString(migration.Version) || seen[key] || strings.TrimSpace(migration.SQL) == "" {
				return nil, fmt.Errorf("invalid or duplicate migration: %s", key)
			}
			seen[key] = true
			migration.Version = key
			plan = append(plan, migration)
		}
	}
	return plan, nil
}

func Migrate(ctx context.Context, s *store.Stores, files fs.FS, mods ...module.Module) error {
	return migrate(ctx, s, files, nil, mods...)
}
func MigrateAll(ctx context.Context, s *store.Stores, files fs.FS, mods ...module.Module) error {
	core := []module.Migration{{Version: "@core/tasks-v1", SQL: task.Schema}, {Version: "@core/objects-v1", SQL: object.Schema}, {Version: "@core/months-v1", SQL: lifecycle.Schema}}
	return migrate(ctx, s, files, core, mods...)
}
func migrate(ctx context.Context, s *store.Stores, files fs.FS, core []module.Migration, mods ...module.Module) error {
	if s.DB == nil {
		return errors.New("YK_POSTGRES required")
	}
	plan, err := migrationPlan(files, mods)
	if err != nil {
		return err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", s.Schema+".migrations"); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+pgx.Identifier{s.Schema}.Sanitize()+"; CREATE TABLE IF NOT EXISTS schema_migrations(version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"); err != nil {
		return err
	}
	for _, step := range append(core, plan...) {
		tag, err := tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES($1) ON CONFLICT DO NOTHING", step.Version)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		if _, err = tx.Exec(ctx, step.SQL); err != nil {
			return fmt.Errorf("migration %s: %w", step.Version, err)
		}
	}
	return tx.Commit(ctx)
}
