package problem_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem/problemtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// Every kind of problem that every API can answer with has a page.
func TestEveryCommonProblemHasAPage(t *testing.T) {
	t.Parallel()
	problemtest.AssertDocumented(t, problem.CommonTypes()...)
}

// A problem carries the id of the trace of its request as trace_id, the name
// of the field of the log, and a problem without a trace has none
// (TPL-0035). Write leaves the problem that it writes as it was.
func TestWriteAddsTheIdOfTheTrace(t *testing.T) {
	t.Parallel()
	ctx, span := telemetrytest.Start(t, "a request")
	defer span.End()
	p := problem.Invalid("The request does not match the API document.", problem.InvalidParam{Pointer: "/name", Detail: "too long"})
	p.TraceID = "an id that the operation made up"

	traced := httptest.NewRecorder()
	problem.Write(ctx, traced, p)
	untraced := httptest.NewRecorder()
	problem.Write(context.Background(), untraced, p)

	var got problem.Problem
	if err := json.Unmarshal(traced.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if want := span.SpanContext().TraceID().String(); got.TraceID != want || len(got.TraceID) != 32 {
		t.Errorf("the problem has the trace_id %q, want %q", got.TraceID, want)
	}
	if got.Status != http.StatusUnprocessableEntity || got.Type != problem.ValidationError.URI() || len(got.Errors) != 1 {
		t.Errorf("the problem is %+v, want the validation error that was written", got)
	}
	if traced.Code != http.StatusUnprocessableEntity || traced.Header().Get("Content-Type") != problem.MediaType {
		t.Errorf("the answer is %d %q, want 422 %q", traced.Code, traced.Header().Get("Content-Type"), problem.MediaType)
	}
	if body := untraced.Body.String(); strings.Contains(body, "trace_id") {
		t.Errorf("the problem without a trace has a trace_id: %s", body)
	}
	if p.TraceID != "an id that the operation made up" {
		t.Errorf("Write changed the problem that it wrote: trace_id %q", p.TraceID)
	}
}
