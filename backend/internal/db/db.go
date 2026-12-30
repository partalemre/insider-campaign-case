// Package db prepares the database: it applies the numbered migration files
// and loads the seed data.
package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Istanbul's calendar must load in an image that has no time zone files

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Istanbul is the calendar in which days are counted.
var Istanbul = mustLoad("Europe/Istanbul")

func mustLoad(name string) *time.Location {
	location, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return location
}

// DayStart is midnight in Istanbul, daysAgo days before the day of now.
func DayStart(now time.Time, daysAgo int) time.Time {
	local := now.In(Istanbul)
	return time.Date(local.Year(), local.Month(), local.Day()-daysAgo, 0, 0, 0, 0, Istanbul)
}

// startLock is taken by Migrate and Seed, so two programs that start at the
// same moment take turns.
const startLock = 7203481

type migration struct {
	version int
	sql     string
}

// migrations reads the embedded files, in the order of their numbers. A file
// is named NNNN_what.sql. The numbers only grow; there may be a gap between
// two of them, so that two pieces of work written side by side can each take
// numbers of their own.
func migrations() ([]migration, error) {
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var list []migration
	for _, name := range names {
		number, _, _ := strings.Cut(strings.TrimPrefix(name, "migrations/"), "_")
		version, err := strconv.Atoi(number)
		if err != nil || len(number) != 4 || version < 1 || (len(list) > 0 && version <= list[len(list)-1].version) {
			return nil, fmt.Errorf("migration %q: files must be numbered 0001, 0002, ... with four digits, each number once", name)
		}
		sql, err := migrationFiles.ReadFile(name)
		if err != nil {
			return nil, err
		}
		list = append(list, migration{version, string(sql)})
	}
	return list, nil
}

// Latest is the number of the newest migration file.
func Latest() int {
	list, err := migrations()
	if err != nil {
		panic(err)
	}
	return list[len(list)-1].version
}

// Migrate applies every migration that the database does not have yet, in
// the order of the numbers, in one transaction: a failed start leaves no
// half-built schema. What the database has is asked file by file and not by
// its highest number: a file with a lower number that arrives later (from
// work that was merged later) is applied too.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	list, err := migrations()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", startLock); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT version FROM schema_migrations")
		if err != nil {
			return err
		}
		versions, err := pgx.CollectRows(rows, pgx.RowTo[int])
		if err != nil {
			return err
		}
		applied := map[int]bool{}
		for _, version := range versions {
			applied[version] = true
		}
		for _, m := range list {
			delete(applied, m.version)
		}
		for version := range applied {
			return fmt.Errorf("the database has migration %d, which this program does not know", version)
		}
		for _, m := range list {
			if slices.Contains(versions, m.version) {
				continue
			}
			// A file holds several statements, so it goes through the simple protocol.
			if _, err := tx.Conn().PgConn().Exec(ctx, m.sql).ReadAll(); err != nil {
				return fmt.Errorf("migration %04d: %w", m.version, err)
			}
			if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", m.version); err != nil {
				return err
			}
		}
		return nil
	})
}

// Ready reports whether the schema is the one this program expects and the
// seed data is there.
func Ready(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	list, err := migrations()
	if err != nil {
		return false, err
	}
	known := make([]int32, len(list))
	for i, m := range list {
		known[i] = int32(m.version)
	}
	var applied int
	var seeded bool
	// The seed's version is read through JSON, so that the question can be
	// asked of a database that does not have the column yet.
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM schema_migrations WHERE version = ANY($2)),
		EXISTS (SELECT 1 FROM installation i WHERE coalesce((to_jsonb(i)->>'seed_version')::int, 1) >= $1)`, SeedVersion, known).Scan(&applied, &seeded)
	if err != nil {
		return false, err
	}
	return applied == len(list) && seeded, nil
}
