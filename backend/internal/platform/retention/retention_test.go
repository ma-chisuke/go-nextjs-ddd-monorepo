package retention_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/retention"
)

const keep = 14 * 24 * time.Hour

// run runs a pruner over remove for the time, in a bubble whose clock moves
// only when everything in it waits, and returns its log.
func run(t *testing.T, lasting time.Duration, remove retention.Delete) string {
	t.Helper()
	var log bytes.Buffer
	ctx, cancel := context.WithTimeout(t.Context(), lasting)
	defer cancel()
	p := retention.NewPruner(remove, keep, slog.New(slog.NewTextHandler(&log, nil)), time.Now)
	if err := p.Run(ctx); err != nil {
		t.Errorf("Run = %v, want nil after the cancellation", err)
	}
	return log.String()
}

// The first look comes at the start, because a process may not live for an
// hour, and each later one takes what became too old since.
func TestThePrunerDeletesWhatIsTooOldAtTheStartAndEachHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var looks []time.Time
		log := run(t, 2*time.Hour+time.Minute, func(_ context.Context, before time.Time) (int64, error) {
			looks = append(looks, before)
			return int64(len(looks) - 1), nil
		})
		first := start.Add(-keep)
		if want := []time.Time{first, first.Add(time.Hour), first.Add(2 * time.Hour)}; !slices.EqualFunc(looks, want, time.Time.Equal) {
			t.Errorf("the pruner deleted what was before %v, want %v", looks, want)
		}
		// The first look deleted nothing, so it has nothing to tell.
		if got := strings.Count(log, "was deleted"); got != 2 || !strings.Contains(log, "rows=1") || !strings.Contains(log, "rows=2") {
			t.Errorf("the log tells of %d deletions, want those of 1 and of 2 rows:\n%s", got, log)
		}
	})
}

func TestThePrunerTriesAgainAfterAFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		looks := 0
		log := run(t, time.Hour+time.Minute, func(context.Context, time.Time) (int64, error) {
			looks++
			if looks == 1 {
				return 0, errors.New("the database is down")
			}
			return 3, nil
		})
		if looks != 2 {
			t.Errorf("the pruner looked %d times, want again after the failure", looks)
		}
		if !strings.Contains(log, "the database is down") || !strings.Contains(log, "rows=3") {
			t.Errorf("the log does not tell of the failure and of the deletion after it:\n%s", log)
		}
	})
}

// A statement that the end of the process cut off is no failure to look at.
func TestThePrunerStopsQuietly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := run(t, time.Minute, func(ctx context.Context, _ time.Time) (int64, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		})
		if log != "" {
			t.Errorf("the pruner logged its own end:\n%s", log)
		}
	})
}
