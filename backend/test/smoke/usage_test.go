//go:build smoke

package smoke

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// usageLine is a line of a run of summarize-usage: the line in which its
// handler says what the run wrote, or the line of platform/job at its end.
type usageLine struct {
	Msg         string `json:"msg"`
	Job         string `json:"job"`
	FirstDay    string `json:"first_day"`
	RowsWritten *int   `json:"rows_written"`
	RowsRemoved *int   `json:"rows_removed"`
}

// summarized returns the line of the handler of summarize-usage in what a
// run printed, and fails the test without it, or without the line of
// platform/job that the job ran.
func summarized(t *testing.T, out string) usageLine {
	t.Helper()
	var found *usageLine
	ran := false
	for line := range strings.Lines(out) {
		var l usageLine
		if json.Unmarshal([]byte(line), &l) != nil {
			continue
		}
		switch l.Msg {
		case "the usage of the rooms was summarized":
			found = &l
		case "the job ran":
			ran = l.Job == "summarize-usage"
		}
	}
	if found == nil || found.RowsWritten == nil || found.RowsRemoved == nil || !ran {
		t.Fatalf("a run of summarize-usage printed no line of its summary or no line that the job ran:\n%s", out)
	}
	return *found
}

// TestSummarizeTheUsageOfTheRooms runs the job summarize-usage of
// Reservation, of the way task, with `make job`, which runs the mode job of
// the command in a container of its own, as the schedule of the job starts a
// task of its own in AWS (TPL-0036). The run ends with the status 0, after
// the lines of its summary and of its end. A second run over the same days
// writes and removes nothing: no reservation of a day that is over changes
// in between.
func TestSummarizeTheUsageOfTheRooms(t *testing.T) {
	summarizeUsage := func() string {
		return runJob(t, exec.CommandContext(t.Context(), "make", "-s", "job", "CONTEXT=reservation", "JOB=summarize-usage"))
	}
	out := summarizeUsage()
	if !strings.Contains(out, "stack: the job summarize-usage of reservation ended with the status 0") {
		t.Fatalf("make job CONTEXT=reservation JOB=summarize-usage did not end with the status 0:\n%s", out)
	}
	first := summarized(t, out)
	again := summarized(t, summarizeUsage())
	// A run at midnight of UTC summarizes the day that just ended.
	if again.FirstDay == first.FirstDay && (*again.RowsWritten != 0 || *again.RowsRemoved != 0) {
		t.Fatalf("a second run over the days from %s wrote %d rows and removed %d, want none", again.FirstDay, *again.RowsWritten, *again.RowsRemoved)
	}
	t.Logf("ok: the job summarize-usage ran twice as a task of its own, from %s: %d rows written, then %d", first.FirstDay, *first.RowsWritten, *again.RowsWritten)
}
