// Package testdb gives integration tests a migrated, empty database.
// Requires TEST_DATABASE_URL. Run with `go test -p 1 ./...` because packages share the database.
package testdb

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"certiflow/backend/internal/store"
)

var (
	once     sync.Once
	setupErr error
)

func New(t testing.TB) *store.Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; start backend-go/docker-compose.test.yml")
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	if !strings.Contains(strings.ToLower(cfg.Database), "test") {
		t.Fatalf("refusing to run: TEST_DATABASE_URL database %q does not contain \"test\"; the harness runs DROP SCHEMA public CASCADE", cfg.Database)
	}
	ctx := context.Background()
	once.Do(func() { setupErr = resetSchema(ctx, url) })
	if setupErr != nil {
		t.Fatalf("test schema: %v", setupErr)
	}
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if _, err := st.Pool().Exec(ctx, `TRUNCATE "SystemAuditLog", "DocumentRequest", "ServiceCharge", "Employee", "User" CASCADE;
		SELECT setval('"DocumentRequest_request_no_seq"', 1, false);`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return st
}

// resetSchema rebuilds public from the Prisma migrations, once per test binary.
func resetSchema(ctx context.Context, url string) error {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return err
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		return err
	}
	files, err := migrationFiles()
	if err != nil {
		return err
	}
	for _, f := range files {
		sql, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if _, err := conn.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
	}
	return nil
}

func migrationFiles() ([]string, error) {
	root, err := moduleRoot()
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(root, "..", "backend", "prisma", "migrations", "*", "migration.sql"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no migrations found under %s", root)
	}
	sort.Strings(files) // folder names start with a timestamp
	return files, nil
}

func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found")
		}
		dir = parent
	}
}
