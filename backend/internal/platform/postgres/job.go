package postgres

import (
	"context"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
)

// The lock of a job (TPL-0036).
//
// Every job holds a lock in the database of its context while it runs, by its
// name, so that two runs of one job never work at the same time, also when a
// run takes longer than the time between two invocations. The lock is an
// advisory lock of PostgreSQL on the key of the job (jobLockKey), which a run
// tries to take and does not wait for: a run that finds it taken ends at
// once, without an error, and says so in its log.
//
// A job of the way Queue does its work in one transaction, which RunJob
// opens: the lock lives as long as that transaction. A job that runs longer
// than one transaction holds the lock on a connection of its own for the
// whole run, with HoldJobLock: job.RunTask does so for a job of the way Task,
// with the lock that JobLock returns. Both take the same key, so the two
// never run one job at the same time either, and a use case of a job of the
// way Task that called RunJob would find the lock taken by its own run.

// lockJob takes the lock of the job until the transaction ends, and reports
// whether it got it: false when another transaction or session holds it.
const lockJob = "SELECT pg_try_advisory_xact_lock($1)"

// The lock of a job for a session, and its release.
const (
	holdJob    = "SELECT pg_try_advisory_lock($1)"
	releaseJob = "SELECT pg_advisory_unlock($1)"
)

// releaseTimeout bounds the release of the lock of a session after the run,
// which does not end with the context of the run: a lock that stays would
// keep every later run from working until its connection closes.
const releaseTimeout = 10 * time.Second

// RunJob runs fn for one invocation of a job of the way Queue, in one
// transaction of Run, in this order:
//
//   - It records the fact of the invocation, as HandleFact does. When the
//     inbox holds the fact already, a delivery of the invocation came before:
//     fn does not run, and RunJob reports job.HandledBefore.
//   - It tries to take the lock of the job until the transaction ends. When
//     another run holds it, fn does not run, and RunJob reports
//     job.LockTaken, and commits the record of the fact: the invocation is
//     handled, and a second delivery of it does not run either. The next
//     invocation does the work, since a job decides by its clock what there
//     is to do.
//   - It runs fn, and reports job.Ran.
//
// After a conflict, Run runs all of it again, the record and the lock
// included, because both went with the rollback. Two deliveries of one
// invocation at the same moment have one effect: the record of the second
// waits for the transaction of the first.
//
// It refuses an invocation without a fact, the invocation of a job of the
// way Task: job.RunTask holds the lock of such a job already, and its use
// case works in transactions of its own.
func RunJob[T any](ctx context.Context, db *DB, bind func(pgx.Tx) T, record RecordFact[T], inv job.Invocation,
	fn func(T) error, opts ...TxOption,
) (job.Outcome, error) {
	if inv.Fact.ID == uuid.Nil {
		return 0, fmt.Errorf("postgres: the invocation of the job %s has no fact: a job of the way %s runs under the lock "+
			"that job.RunTask holds, and its use case works without RunJob", inv.Job, job.Task)
	}
	type locking struct {
		tx pgx.Tx
		s  T
	}
	key := jobLockKey(inv.Context, inv.Job)
	var outcome job.Outcome
	err := Run(ctx, db, func(tx pgx.Tx) locking { return locking{tx: tx, s: bind(tx)} }, func(l locking) error {
		isNew, err := record(ctx, l.s, inv.Fact)
		if err != nil {
			return fmt.Errorf("record the fact %s: %w", inv.Fact.ID, err)
		}
		if !isNew {
			outcome = job.HandledBefore
			return nil
		}
		var locked bool
		if err := l.tx.QueryRow(ctx, lockJob, key).Scan(&locked); err != nil {
			return fmt.Errorf("lock the job %s: %w", inv.Job, err)
		}
		if !locked {
			outcome = job.LockTaken
			return nil
		}
		if err := fn(l.s); err != nil {
			return err
		}
		outcome = job.Ran
		return nil
	}, opts...)
	if err != nil {
		return 0, err
	}
	return outcome, nil
}

// HoldJobLock runs fn while it holds the lock of the job of the context on a
// connection of the writer that it keeps for the run, and reports whether it
// held the lock: when another run holds it, fn does not run, and HoldJobLock
// returns false and no error. It releases the lock when fn returns. fn opens
// its transactions as it needs, on other connections of the pool.
//
// It is the lock of a job that runs longer than one transaction, such as a
// job of the way that runs as a task of its own (TPL-0036). When the
// connection breaks during the run, PostgreSQL releases the lock with it, and
// fn goes on without it: the work of a job is safe to run twice.
func HoldJobLock(ctx context.Context, db *DB, contextName, name string, fn func(context.Context) error) (bool, error) {
	key := jobLockKey(contextName, name)
	conn, err := db.writer.Acquire(ctx)
	if err != nil {
		return false, fmt.Errorf("postgres: a connection for the lock of the job %s: %w", name, err)
	}
	var locked bool
	if err := conn.QueryRow(ctx, holdJob, key).Scan(&locked); err != nil {
		conn.Release()
		return false, fmt.Errorf("postgres: lock the job %s: %w", name, err)
	}
	if !locked {
		conn.Release()
		return false, nil
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
		defer cancel()
		var released bool
		if err := conn.QueryRow(releaseCtx, releaseJob, key).Scan(&released); err != nil || !released {
			// A connection that may still hold the lock goes, and the lock
			// with it.
			_ = conn.Hijack().Close(releaseCtx)
			return
		}
		conn.Release()
	}()
	return true, fn(ctx)
}

// JobLock returns the lock of the jobs of the database for job.RunTask:
// HoldJobLock on db.
func JobLock(db *DB) job.Lock {
	return func(ctx context.Context, contextName, name string, fn func(context.Context) error) (bool, error) {
		return HoldJobLock(ctx, db, contextName, name, fn)
	}
}

// jobLockKey is the key of the lock of a job: 64 bits of the hash FNV-1a of
// the type of the messages of the job, such as
// "reservation.job.remind-organizers". The keys of advisory locks are shared
// by every schema of the database, and the name of the context keeps the jobs
// of two contexts apart. Two jobs that share a key take turns, which costs a
// run and nothing else.
func jobLockKey(contextName, name string) int64 {
	h := fnv.New64a()
	// The Write of a hash never fails.
	_, _ = h.Write([]byte(job.Type(contextName, name)))
	var key int64
	for _, b := range h.Sum(nil) {
		key = key<<8 | int64(b)
	}
	return key
}
