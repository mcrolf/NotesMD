// Package testdb gives each test its own PostgreSQL database. Run the tests with `make test-go`.
package testdb

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// New creates an empty database, removes it after the test, and returns its URL.
// The test is skipped when TEST_DATABASE_URL is not set, except in CI, where that is an error.
func New(t *testing.T) string {
	t.Helper()
	serverURL := os.Getenv("TEST_DATABASE_URL")
	if serverURL == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL is not set")
		}
		t.Skip("needs PostgreSQL; run `make test-go`")
	}
	address, err := url.Parse(serverURL)
	if err != nil {
		t.Fatal("TEST_DATABASE_URL is not a valid URL")
	}
	name := "test_" + strings.ToLower(rand.Text())
	execute(t, serverURL, "CREATE DATABASE "+name)
	t.Cleanup(func() { execute(t, serverURL, "DROP DATABASE "+name+" WITH (FORCE)") })
	address.Path = "/" + name
	return address.String()
}

func execute(t *testing.T, databaseURL, sql string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
}
