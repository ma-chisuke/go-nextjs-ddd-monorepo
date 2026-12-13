// Package postgres opens the connection pools of a service, and runs the
// database work of a use case as a function in one transaction, which runs
// again after a conflict (TPL-0032). The adapter of a context implements the
// port of its use cases with Run and ReadStale.
//
// A service has a pool of the writer, and may have a second one, of the
// reader endpoint of the cluster, for the reads that a use case runs through
// ReadStale. Without it, those reads go to the writer as well.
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

	"github.com/jackc/pgx/v5/pgconn"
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

// Open returns a pool of the writer at url. It opens no connection yet: the
// first query does, so starting a service does not wake the database.
//
// The pool accepts a connection only to an instance that takes writes, as
// target_session_attrs=read-write does: after a failover, the name of the
// writer can point to the old writer, which is a reader now, for a while,
// and a connection there would fail at its first write. Until the name
// points to the new writer, the pool opens no connection, and a query fails
// at once.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	return open(ctx, url, pgconn.ValidateConnectTargetSessionAttrsReadWrite)
}

// OpenReader returns a pool of the reader endpoint at url, for the functions
// of ReadStale. It accepts a connection to any instance: a reader endpoint
// reaches the writer when the cluster has no reader, and may do so for a
// while after a failover, which does no harm to reads.
func OpenReader(ctx context.Context, url string) (*pgxpool.Pool, error) {
	return open(ctx, url, nil)
}

// OpenDB opens the database of a service: the pool of the writer at url
// (Open), and the pool of the reader at readURL (OpenReader) when readURL is
// not empty. Without a reader, ReadStale runs on the writer. Close closes
// both pools.
func OpenDB(ctx context.Context, url, readURL string) (*DB, error) {
	writer, err := Open(ctx, url)
	if err != nil {
		return nil, err
	}
	db := NewDB(writer)
	if readURL == "" {
		return db, nil
	}
	reader, err := OpenReader(ctx, readURL)
	if err != nil {
		writer.Close()
		return nil, fmt.Errorf("postgres: the reader: %w", err)
	}
	db.reader = reader
	return db, nil
}

// open returns a pool for the database at url. A validate that is not nil
// checks each new connection before the pool uses it.
func open(ctx context.Context, url string, validate pgconn.ValidateConnectFunc) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("postgres: the database URL is not valid: %w", err)
	}
	cfg.MinConns = minConns
	cfg.MaxConnIdleTime = maxConnIdleTime
	cfg.MaxConnLifetime = maxConnLifetime
	cfg.ConnConfig.ConnectTimeout = connectTimeout
	if validate != nil {
		cfg.ConnConfig.ValidateConnect = validate
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	return pool, nil
}
