// Package postgres opens the connection pool of a service, and runs the
// database work of a use case as a function in one transaction, which runs
// again after a conflict (TPL-0032). The adapter of a context implements the
// port of its use cases with Run and ReadStale.
//
// It also holds the inbox of a consumer of events (TPL-0031): HandleFact and
// ActOnFact record the fact of an event in a table of the consumer's own
// schema, in the transaction of its work, and skip a fact that was handled
// before (inbox.go).
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool settings. They let an idle database pause (TPL-0016): the pool keeps no
// connection open when nothing uses it, and gives a paused database time to
// resume when the first query arrives.
const (
	minConns        = 0
	maxConnIdleTime = 3 * time.Minute
	maxConnLifetime = 30 * time.Minute
	connectTimeout  = 30 * time.Second
)

// Open returns a pool for the database at url. It opens no connection yet:
// the first query does, so starting a service does not wake the database.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("postgres: the database URL is not valid: %w", err)
	}
	cfg.MinConns = minConns
	cfg.MaxConnIdleTime = maxConnIdleTime
	cfg.MaxConnLifetime = maxConnLifetime
	cfg.ConnConfig.ConnectTimeout = connectTimeout
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	return pool, nil
}
