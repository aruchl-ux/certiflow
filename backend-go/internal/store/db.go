// Package store holds all SQL. Table and column names match the Prisma schema.
package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// nowUTC matches Prisma, which stores UTC in timestamp(3) columns.
const nowUTC = `(now() AT TIME ZONE 'UTC')`

var ErrNotFound = errors.New("store: not found")

type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Store struct {
	pool *pgxpool.Pool
	db   querier
}

// prismaOnlyParams are DATABASE_URL query params Prisma understands. pgx would send them to
// Postgres as runtime parameters, which fails ("unrecognized configuration parameter").
var prismaOnlyParams = []string{"pgbouncer", "connection_limit", "pool_timeout", "socket_timeout", "statement_cache_size", "schema"}

// cleanURL strips Prisma-only params from a postgres:// URL. Keyword/value DSNs are returned unchanged.
func cleanURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return raw
	}
	q := u.Query()
	for _, k := range prismaOnlyParams {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Open connects with the simple protocol so it works behind PgBouncer transaction mode (Supabase port 6543).
func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(cleanURL(dsn))
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &Store{pool: pool, db: pool}, nil
}

func (s *Store) Close()              { s.pool.Close() }
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// WithTx runs fn in a transaction. Call it on the root store only (no nesting).
func (s *Store) WithTx(ctx context.Context, fn func(tx *Store) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(&Store{pool: s.pool, db: tx})
	})
}

func IsUniqueViolation(err error) bool     { return pgCode(err) == "23505" }
func IsForeignKeyViolation(err error) bool { return pgCode(err) == "23503" }

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func affected(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// utcPtr converts to UTC. Under the simple protocol pgx inlines the offset, and a cast to
// timestamp(3) would drop it, storing the wrong wall time. nil stays nil.
func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// utcValue normalizes time.Time / *time.Time values; other values pass through.
func utcValue(v any) any {
	switch t := v.(type) {
	case time.Time:
		return t.UTC()
	case *time.Time:
		return utcPtr(t)
	}
	return v
}

// isUniqueViolationOn reports whether err is a Postgres unique violation on the named constraint.
func isUniqueViolationOn(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == constraint
}
