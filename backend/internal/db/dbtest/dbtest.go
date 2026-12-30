// Package dbtest gives every test its own empty database.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
)

// template is a database with the schema and no rows. Each test database is a
// copy of it, which is much faster than running the migrations every time.
var template = fmt.Sprintf("test_template_%d", db.Latest())

// New creates a database that only this test uses and removes it afterwards.
// The schema is applied; there are no rows. A worker that happens to run
// against the main database never sees it.
//
// Without DATABASE_URL the test fails: a test that needs the database is
// never skipped.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	admin := os.Getenv("DATABASE_URL")
	if admin == "" {
		t.Fatal("DATABASE_URL is not set: this test needs the real database")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("connect to the database: %v", err)
	}
	defer conn.Close(ctx)

	// Test packages run at the same time; the lock lets one of them build the
	// template while the others wait.
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(7203482)"); err != nil {
		t.Fatal(err)
	}
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", template).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+template); err != nil {
			t.Fatal(err)
		}
		pool, err := pgxpool.New(ctx, withDatabase(t, admin, template))
		if err != nil {
			t.Fatal(err)
		}
		err = db.Migrate(ctx, pool)
		pool.Close() // a database with open connections cannot be copied
		if err != nil {
			t.Fatalf("migrate the template: %v", err)
		}
	}
	random := make([]byte, 8)
	rand.Read(random)
	name := "test_" + hex.EncodeToString(random)
	_, err = conn.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE "+template)
	if _, unlockErr := conn.Exec(ctx, "SELECT pg_advisory_unlock(7203482)"); unlockErr != nil {
		t.Fatal(unlockErr)
	}
	if err != nil {
		t.Fatalf("create the test database: %v", err)
	}

	pool, err := pgxpool.New(ctx, withDatabase(t, admin, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		conn, err := pgx.Connect(ctx, admin)
		if err != nil {
			return
		}
		defer conn.Close(ctx)
		conn.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
	})
	return pool
}

func withDatabase(t *testing.T, address, name string) string {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}
