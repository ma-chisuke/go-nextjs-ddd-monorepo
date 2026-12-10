package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// pgError returns an error of PostgreSQL with the SQLSTATE, wrapped as a
// store wraps it.
func pgError(code string) error {
	return fmt.Errorf("store: %w", &pgconn.PgError{Severity: "ERROR", Code: code, Message: "from the test"})
}

var errBusiness = errors.New("a rule of the business refuses the change")

func TestTheErrorsAfterWhichAFunctionRunsAgain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		err           error
		write, readOK bool // another try on the writer; on the reader
	}{
		{"a row that changed", fmt.Errorf("update: %w", ErrConflict), true, true},
		{"a serialization failure", pgError("40001"), true, true},
		{"a deadlock", pgError("40P01"), true, true},
		{"a writer that takes no writes", pgError("25006"), true, false},
		{"a unique constraint", pgError("23505"), false, false},
		{"an exclusion constraint", pgError("23P01"), false, false},
		{"a canceled query", pgError("57014"), false, false},
		{"a context that ended", context.Canceled, false, false},
		{"a deadline that passed", context.DeadlineExceeded, false, false},
		{"an error of the business", errBusiness, false, false},
		{"too many conflicts", ErrTooManyConflicts, false, false},
		{"no error", nil, false, false},
	}
	for _, tt := range tests {
		if got := conflict(tt.err); got != tt.write {
			t.Errorf("%s: conflict is %t, want %t", tt.name, got, tt.write)
		}
		if got := readConflict(tt.err); got != tt.readOK {
			t.Errorf("%s: readConflict is %t, want %t", tt.name, got, tt.readOK)
		}
	}
}

// tries is a function that fails with the errors in order, one for each
// try, and then succeeds. It counts its tries.
type tries struct {
	errs []error
	n    int
}

func (f *tries) try(context.Context) error {
	f.n++
	if f.n <= len(f.errs) {
		return f.errs[f.n-1]
	}
	return nil
}

// waits is a wait that records the pauses instead of waiting for them, and
// fails when err is set.
type waits struct {
	pauses []time.Duration
	err    error
}

func (w *waits) wait(_ context.Context, d time.Duration) error {
	w.pauses = append(w.pauses, d)
	return w.err
}

// fixedPauses returns n milliseconds after the try n, so that a test sees
// which pause came after which try.
func fixedPauses(n int) time.Duration {
	return time.Duration(n) * time.Millisecond
}

func newRetry(w *waits) retry {
	return retry{tries: maxTries, pause: fixedPauses, wait: w.wait}
}

func TestAFunctionRunsAgainAfterAConflict(t *testing.T) {
	t.Parallel()
	conflicts := []error{fmt.Errorf("update: %w", ErrConflict), pgError("40001"), pgError("40P01"), pgError("25006")}
	for _, first := range conflicts {
		f, w := &tries{errs: []error{first}}, &waits{}
		if err := newRetry(w).do(t.Context(), conflict, f.try); err != nil {
			t.Errorf("%v: got %v, want the second try to succeed", first, err)
		}
		if f.n != 2 || !slices.Equal(w.pauses, []time.Duration{time.Millisecond}) {
			t.Errorf("%v: %d tries and the pauses %v, want 2 tries with the pause of the first between them", first, f.n, w.pauses)
		}
	}

	// The third try is the last one.
	f, w := &tries{errs: conflicts[:2]}, &waits{}
	if err := newRetry(w).do(t.Context(), conflict, f.try); err != nil || f.n != 3 {
		t.Errorf("got %v after %d tries, want the third try to succeed", err, f.n)
	}
	if !slices.Equal(w.pauses, []time.Duration{time.Millisecond, 2 * time.Millisecond}) {
		t.Errorf("got the pauses %v, want those after the first and the second try", w.pauses)
	}
}

func TestAFunctionRunsThreeTimesAtMost(t *testing.T) {
	t.Parallel()
	last := pgError("40001")
	f, w := &tries{errs: []error{ErrConflict, pgError("40P01"), last, nil}}, &waits{}
	err := newRetry(w).do(t.Context(), conflict, f.try)
	if !errors.Is(err, ErrTooManyConflicts) || !errors.Is(err, last) {
		t.Errorf("got %v, want ErrTooManyConflicts with the conflict of the last try", err)
	}
	if want := "postgres: every try of the function met a conflict: 3 tries: store: ERROR: from the test (SQLSTATE 40001)"; err == nil || err.Error() != want {
		t.Errorf("got the message %v, want %q", err, want)
	}
	// No pause follows the last try.
	if f.n != 3 || len(w.pauses) != 2 {
		t.Errorf("%d tries and %d pauses, want 3 tries and 2 pauses", f.n, len(w.pauses))
	}
}

func TestAFunctionDoesNotRunAgainAfterAnotherError(t *testing.T) {
	t.Parallel()
	for _, err := range []error{errBusiness, pgError("23505"), pgError("23P01"), context.Canceled} {
		f, w := &tries{errs: []error{err}}, &waits{}
		if got := newRetry(w).do(t.Context(), conflict, f.try); !errors.Is(got, err) || got.Error() != err.Error() {
			t.Errorf("got %v, want the error of the function as it is, %v", got, err)
		}
		if f.n != 1 || len(w.pauses) != 0 {
			t.Errorf("%v: %d tries and %d pauses, want 1 try and no pause", err, f.n, len(w.pauses))
		}
	}
	// A function that succeeds runs once.
	f, w := &tries{}, &waits{}
	if err := newRetry(w).do(t.Context(), conflict, f.try); err != nil || f.n != 1 || len(w.pauses) != 0 {
		t.Errorf("got %v after %d tries and %d pauses, want success after 1 try", err, f.n, len(w.pauses))
	}
}

// A write in a read-only transaction fails on every try, so it is not tried
// again: the function gets the error of the database.
func TestAWriteOnTheReaderDoesNotRunAgain(t *testing.T) {
	t.Parallel()
	readOnly := pgError("25006")
	f, w := &tries{errs: []error{readOnly}}, &waits{}
	if err := newRetry(w).do(t.Context(), readConflict, f.try); !errors.Is(err, readOnly) || err.Error() != readOnly.Error() || f.n != 1 {
		t.Errorf("got %v after %d tries, want the error of the database after 1 try", err, f.n)
	}
	f, w = &tries{errs: []error{pgError("40001")}}, &waits{}
	if err := newRetry(w).do(t.Context(), readConflict, f.try); err != nil || f.n != 2 {
		t.Errorf("got %v after %d tries, want a serialization failure on the reader to be tried again", err, f.n)
	}
}

// A context that ends during a pause ends the tries, with its error and the
// conflict before it.
func TestAContextThatEndsDuringAPause(t *testing.T) {
	t.Parallel()
	f, w := &tries{errs: []error{ErrConflict}}, &waits{err: context.Canceled}
	err := newRetry(w).do(t.Context(), conflict, f.try)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrConflict) || errors.Is(err, ErrTooManyConflicts) {
		t.Errorf("got %v, want the end of the context after the conflict", err)
	}
	if f.n != 1 {
		t.Errorf("%d tries, want 1", f.n)
	}
}

func TestThePausesGrowAndVary(t *testing.T) {
	t.Parallel()
	pause := pauses(rand.Reader)
	for n := 1; n <= maxTries; n++ {
		full := firstPause << (n - 1)
		seen := map[time.Duration]bool{}
		for range 100 {
			d := pause(n)
			if d < full/2 || d >= full {
				t.Fatalf("the pause after try %d is %s, want it from %s to below %s", n, d, full/2, full)
			}
			seen[d] = true
		}
		if len(seen) < 10 {
			t.Errorf("100 pauses after try %d took %d values, want them to vary", n, len(seen))
		}
	}
}

// failingReader is a source of random numbers that fails.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("no random numbers") }

// Without random numbers, the pause is the longest that it can be, so that
// the tries still wait.
func TestAPauseWithoutRandomNumbers(t *testing.T) {
	t.Parallel()
	pause := pauses(failingReader{})
	for n := 1; n <= maxTries; n++ {
		if got, want := pause(n), firstPause<<(n-1); got != want {
			t.Errorf("the pause after try %d is %s without random numbers, want %s", n, got, want)
		}
	}
}

func TestWaitStopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	if err := wait(t.Context(), time.Millisecond); err != nil {
		t.Errorf("got %v, want the pause to pass", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	start := time.Now()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
	if waited := time.Since(start); waited > time.Minute {
		t.Errorf("waited %s for a context that had ended", waited)
	}
}

func TestTheOptionsOfATransaction(t *testing.T) {
	t.Parallel()
	var options pgx.TxOptions
	Serializable()(&options)
	if options.IsoLevel != pgx.Serializable {
		t.Errorf("Serializable sets the level %q", options.IsoLevel)
	}
	db := NewDB(nil)
	if db.retry.tries != 3 || db.reader != db.writer {
		t.Errorf("got %d tries and a reader of its own, want 3 tries on the writer", db.retry.tries)
	}
}
