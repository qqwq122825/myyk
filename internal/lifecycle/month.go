// Package lifecycle manages only monthly children explicitly created by Plan.
// The parent must be range partitioned on a UTC timestamp.
package lifecycle

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ykgo.local/core/internal/object"
)

const Schema = `CREATE TABLE yk_partitions(
 parent_name text NOT NULL,month date NOT NULL,child_oid oid NOT NULL,
 state text NOT NULL CHECK(state IN ('attached','detached','archived')),
 chunks text[],rows bigint,PRIMARY KEY(parent_name,month));`

var identifier = regexp.MustCompile("^[a-z][a-z0-9_]{0,37}$")

type Plan struct {
	PG         *pgxpool.Pool
	Parent     string
	KeepMonths int // including current UTC month
	Archive    object.Store
	// Called inside the final transaction. The table argument is quoted.
	Aggregate func(ctx context.Context, tx pgx.Tx, table string, month time.Time) error
}

func (p Plan) Name() string                  { return "partition." + p.Parent }
func (Plan) Every() time.Duration            { return time.Hour }
func (Plan) Timeout() time.Duration          { return 15 * time.Minute }
func (p Plan) Run(ctx context.Context) error { return p.Advance(ctx, time.Now()) }
func month(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
func (p Plan) child(m time.Time) string {
	return pgx.Identifier{p.Parent + "_" + m.Format("200601")}.Sanitize()
}
func (p Plan) lock(ctx context.Context, tx pgx.Tx) error {
	if !identifier.MatchString(p.Parent) {
		return errors.New("invalid partition parent")
	}
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(current_schema()||$1,0))", "/monthly/"+p.Parent)
	return err
}
func (p Plan) Ensure(ctx context.Context, at time.Time) error {
	m := month(at)
	return pgx.BeginFunc(ctx, p.PG, func(tx pgx.Tx) error {
		if err := p.lock(ctx, tx); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM yk_partitions WHERE parent_name=$1 AND month=$2)", p.Parent, m).Scan(&exists); err != nil || exists {
			return err
		}
		// Never adopt a pre-existing table with an unknown provenance.
		sql := fmt.Sprintf("CREATE TABLE %s PARTITION OF %s FOR VALUES FROM ('%s') TO ('%s')", p.child(m), pgx.Identifier{p.Parent}.Sanitize(), m.Format(time.RFC3339), m.AddDate(0, 1, 0).Format(time.RFC3339))
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO yk_partitions(parent_name,month,child_oid,state) VALUES($1,$2,to_regclass($3),'attached')", p.Parent, m, p.child(m))
		return err
	})
}

// Detach in a short transaction, then export under a child-only lock.
// A failed export leaves the detached relation and its journal entry intact.
func (p Plan) Advance(ctx context.Context, now time.Time) error {
	if p.KeepMonths < 1 || p.KeepMonths > 1200 || p.Archive == nil || p.PG == nil {
		return errors.New("invalid retention plan")
	}
	current := month(now)
	if err := p.Ensure(ctx, current.AddDate(0, 1, 0)); err != nil {
		return err
	}
	cutoff := current.AddDate(0, 1-p.KeepMonths, 0)
	for {
		var m time.Time
		err := pgx.BeginFunc(ctx, p.PG, func(tx pgx.Tx) error {
			if err := p.lock(ctx, tx); err != nil {
				return err
			}
			var state string
			err := tx.QueryRow(ctx, "SELECT month,state FROM yk_partitions WHERE parent_name=$1 AND month<$2 AND state!='archived' ORDER BY month LIMIT 1 FOR UPDATE", p.Parent, cutoff).Scan(&m, &state)
			if err != nil || state == "detached" {
				return err
			}
			table := p.child(m)
			if _, err = tx.Exec(ctx, "ALTER TABLE "+pgx.Identifier{p.Parent}.Sanitize()+" DETACH PARTITION "+table); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, "UPDATE yk_partitions SET state='detached' WHERE parent_name=$1 AND month=$2 AND child_oid=to_regclass($3)", p.Parent, m, table)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return errors.New("partition identity changed")
			}
			return nil
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = p.archive(ctx, m); err != nil {
			return err
		}
	}
}

func (p Plan) archive(ctx context.Context, m time.Time) error {
	return pgx.BeginFunc(ctx, p.PG, func(tx pgx.Tx) error {
		if err := p.lock(ctx, tx); err != nil {
			return err
		}
		var state string
		if err := tx.QueryRow(ctx, "SELECT state FROM yk_partitions WHERE parent_name=$1 AND month=$2 FOR UPDATE", p.Parent, m).Scan(&state); err != nil {
			return err
		}
		if state == "archived" {
			return nil
		}
		table := p.child(m)
		if _, err := tx.Exec(ctx, "LOCK TABLE "+table+" IN ACCESS EXCLUSIVE MODE"); err != nil {
			return err
		}
		var safe bool
		if err := tx.QueryRow(ctx, `SELECT state='detached' AND child_oid=to_regclass($3)
   AND NOT EXISTS(SELECT FROM pg_inherits WHERE inhrelid=child_oid)
   FROM yk_partitions WHERE parent_name=$1 AND month=$2`, p.Parent, m, table).Scan(&safe); err != nil {
			return err
		}
		if !safe {
			return errors.New("refusing to drop unverified partition")
		}
		if _, err := tx.Exec(ctx, "SET LOCAL row_security=off"); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT row_to_json(t)::text FROM "+table+" AS t")
		if err != nil {
			return err
		}
		defer rows.Close()
		keys := []string{}
		var buf bytes.Buffer
		var count int64
		save := func() error {
			if buf.Len() == 0 {
				return nil
			}
			key := fmt.Sprintf("%s/%s/%x", p.Parent, m.Format("200601"), sha256.Sum256(buf.Bytes()))
			if err := p.Archive.Put(ctx, key, buf.Bytes()); err != nil {
				return err
			}
			read, err := p.Archive.Get(ctx, key)
			if err != nil {
				return err
			}
			if !bytes.Equal(read, buf.Bytes()) {
				return errors.New("archive verification failed")
			}
			keys = append(keys, key)
			buf.Reset()
			return nil
		}
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				return err
			}
			if len(line)+1 > object.MaxSize {
				return errors.New("archive row too large")
			}
			if buf.Len()+len(line)+1 > 1<<20 {
				if err := save(); err != nil {
					return err
				}
			}
			buf.WriteString(line)
			buf.WriteByte('\n')
			count++
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if err = save(); err != nil {
			return err
		}
		if p.Aggregate != nil {
			if err = p.Aggregate(ctx, tx, table, m); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, "UPDATE yk_partitions SET state='archived', chunks=$3, rows=$4 WHERE parent_name=$1 AND month=$2", p.Parent, m, keys, count); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DROP TABLE "+table)
		return err
	})
}
