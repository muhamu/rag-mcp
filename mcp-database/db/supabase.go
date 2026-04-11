// Package db manages the pgx connection pool to Supabase PostgreSQL.
package db

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var Pool *pgxpool.Pool

// Connect initialises the connection pool using SUPABASE_DB_URL from the
// environment.  The URL may contain a raw '#' in the password (as Supabase
// sometimes generates); this function percent-encodes it so pgx can parse the
// URL correctly.
func Connect(ctx context.Context) error {
	rawURL := os.Getenv("SUPABASE_DB_URL")
	if rawURL == "" {
		return fmt.Errorf("SUPABASE_DB_URL is not set")
	}

	connString, err := sanitiseDSN(rawURL)
	if err != nil {
		return fmt.Errorf("invalid SUPABASE_DB_URL: %w", err)
	}

	cfg, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return fmt.Errorf("parse db config: %w", err)
	}

	cfg.MaxConns = 10
	cfg.MinConns = 2
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 1 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("create pool: %w", err)
	}

	// Smoke-test the connection.
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return fmt.Errorf("ping supabase: %w", err)
	}

	Pool = pool
	return nil
}

// Close releases the pool.  Call this on shutdown.
func Close() {
	if Pool != nil {
		Pool.Close()
	}
}

// sanitiseDSN percent-encodes special characters in the password field of a
// postgresql:// DSN so that net/url can parse it correctly.
// Supabase sometimes includes '#' in generated passwords.
func sanitiseDSN(raw string) (string, error) {
	// Fast path: if no '#' after the scheme, nothing to fix.
	if !strings.Contains(raw, "#") {
		return raw, nil
	}

	// Split on "://" to get the authority+path portion.
	parts := strings.SplitN(raw, "://", 2)
	if len(parts) != 2 {
		return raw, nil
	}
	scheme := parts[0]
	rest := parts[1] // userinfo@host:port/dbname

	// The authority ends at the first '/' after the host.
	slashIdx := strings.Index(rest, "/")
	var authority, dbpath string
	if slashIdx >= 0 {
		authority = rest[:slashIdx]
		dbpath = rest[slashIdx:]
	} else {
		authority = rest
		dbpath = ""
	}

	// Split userinfo from host.
	atIdx := strings.LastIndex(authority, "@")
	if atIdx < 0 {
		return raw, nil
	}
	userinfo := authority[:atIdx]
	hostport := authority[atIdx+1:]

	// Split user from password.
	colonIdx := strings.Index(userinfo, ":")
	if colonIdx < 0 {
		return raw, nil
	}
	user := userinfo[:colonIdx]
	password := userinfo[colonIdx+1:]

	// Percent-encode the password.
	encodedPassword := url.QueryEscape(password)
	// QueryEscape encodes space as '+' — use PathEscape instead for passwords.
	encodedPassword = url.PathEscape(password)

	return fmt.Sprintf("%s://%s:%s@%s%s", scheme, user, encodedPassword, hostport, dbpath), nil
}

// Ping checks that the pool is healthy.
func Ping(ctx context.Context) error {
	if Pool == nil {
		return fmt.Errorf("pool not initialised")
	}
	return Pool.Ping(ctx)
}
