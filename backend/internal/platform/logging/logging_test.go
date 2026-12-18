package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// lines decodes each line of a log.
func lines(t *testing.T, log *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.Lines(log.String()) {
		var fields map[string]any
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			t.Fatalf("a line of the log is no JSON object: %v\n%s", err, line)
		}
		out = append(out, fields)
	}
	return out
}

// keys returns the names of the fields of a line, in the order of the line.
func keys(t *testing.T, line string) []string {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(line))
	if _, err := decoder.Token(); err != nil {
		t.Fatal(err)
	}
	var names []string
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			t.Fatal(err)
		}
		key, ok := name.(string)
		if !ok {
			t.Fatalf("a line has the token %v where a name of a field belongs", name)
		}
		names = append(names, key)
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			t.Fatal(err)
		}
	}
	return names
}

func TestNewRefusesAnUnknownLevel(t *testing.T) {
	t.Parallel()
	if _, err := logging.New(&bytes.Buffer{}, "loud", "facility"); err == nil {
		t.Error("New accepted the level loud")
	}
	logger, err := logging.New(&bytes.Buffer{}, "warn", "facility")
	if err != nil {
		t.Fatal(err)
	}
	if logger.Enabled(t.Context(), slog.LevelInfo) || !logger.Enabled(t.Context(), slog.LevelWarn) {
		t.Error("a logger of the level warn does not log warnings alone")
	}
}

// A line that is written in the context of a span carries the ids of its
// trace and of its span at the top level, after the service, also inside a
// group of the logger; a line without a span has neither (TPL-0035).
func TestALineCarriesTheIdsOfItsSpan(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	logger, err := logging.New(&log, "info", "reservation")
	if err != nil {
		t.Fatal(err)
	}
	ctx, span := telemetrytest.Start(t, "a request")
	defer span.End()
	traceID, spanID := span.SpanContext().TraceID().String(), span.SpanContext().SpanID().String()

	logger.InfoContext(ctx, "in the span", slog.String("event_type", "reservation.ReservationConfirmed.v1"))
	logger.InfoContext(context.Background(), "outside any span")
	logger.With(slog.String("relay", "outbox")).WithGroup("caller").InfoContext(ctx, "in a group", slog.String("kind", "person"))
	logger.WithGroup("").With().InfoContext(ctx, "without a group")

	got := lines(t, &log)
	if len(got) != 4 {
		t.Fatalf("the log has %d lines, want 4:\n%s", len(got), log.String())
	}
	for _, i := range []int{0, 2, 3} {
		if got[i]["trace_id"] != traceID || got[i]["span_id"] != spanID || got[i]["service"] != "reservation" {
			t.Errorf("line %d has the trace %v, the span %v, and the service %v, want %s, %s, and reservation",
				i+1, got[i]["trace_id"], got[i]["span_id"], got[i]["service"], traceID, spanID)
		}
	}
	if _, ok := got[1]["trace_id"]; ok {
		t.Errorf("the line outside any span has a trace_id: %v", got[1])
	}
	if _, ok := got[1]["span_id"]; ok {
		t.Errorf("the line outside any span has a span_id: %v", got[1])
	}
	if group, _ := got[2]["caller"].(map[string]any); group["kind"] != "person" || got[2]["relay"] != "outbox" {
		t.Errorf("the line in a group lost the attributes of the logger or of the group: %v", got[2])
	}
	all := strings.Split(strings.TrimSpace(log.String()), "\n")
	if order := strings.Join(keys(t, all[0]), " "); order != "time level msg service trace_id span_id event_type" {
		t.Errorf("the fields of a line come in the order %q, want the ids after the service and before the attributes of the line", order)
	}
	if order := strings.Join(keys(t, all[2]), " "); order != "time level msg service trace_id span_id relay caller" {
		t.Errorf("the fields of a line of a group come in the order %q, want the ids at the top level, after the service", order)
	}
}

// The logger passes the context on to the handler, so a handler of its own
// sees what the context carries.
func TestTracedKeepsWhatTheHandlerSays(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	logger := slog.New(logging.Traced(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelWarn})))
	ctx, span := telemetrytest.Start(t, "a request")
	defer span.End()
	logger.InfoContext(ctx, "below the level")
	logger.WarnContext(ctx, "at the level")
	got := lines(t, &log)
	if len(got) != 1 || got[0]["msg"] != "at the level" || got[0]["trace_id"] != span.SpanContext().TraceID().String() {
		t.Errorf("the log is %v, want the warning alone, with its trace", got)
	}
}
