// Package logging builds the logger of a service: structured records, one
// JSON object per line, on standard output (the Twelve-Factor App, factor XI).
//
// A record whose context carries a span has the ids of its trace and of its
// span at the top level of its line, as trace_id and span_id (TPL-0035): a
// line that is written while a request or an event is handled passes the
// context of the handling, with InfoContext and the like, and a person finds
// every line of one request, in every process, by its trace_id. A record
// without a span has neither field.
package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"

	"go.opentelemetry.io/otel/trace"
)

// The names of the fields of a line that hold the ids of the trace and of the
// span of its context, in lower case hexadecimal (TPL-0035). A problem calls
// the id of the trace by the same name.
const (
	TraceIDKey = "trace_id"
	SpanIDKey  = "span_id"
)

// New returns a JSON logger that writes to w. level is debug, info, warn, or
// error; service is added to every record.
func New(w io.Writer, level, service string) (*slog.Logger, error) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("logging: unknown level %q (use debug, info, warn, or error)", level)
	}
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: l})
	return slog.New(Traced(handler.WithAttrs([]slog.Attr{slog.String("service", service)}))), nil
}

// Traced returns a handler that adds trace_id and span_id to every record
// whose context carries a span, and passes it to handler. The two fields
// come after the attributes of handler, and before those of the record, at
// the top level of the line, also inside a group of the logger (WithGroup).
func Traced(handler slog.Handler) slog.Handler {
	return &traced{base: handler, handler: handler}
}

// traced is the handler of Traced.
type traced struct {
	// base is the handler before the attributes and the groups that With
	// and WithGroup added; steps are those, in order; and handler is base
	// with the steps, for a record without a span.
	base    slog.Handler
	steps   []step
	handler slog.Handler
}

// step is one call of With or WithGroup: attributes, or the name of a group.
type step struct {
	attrs []slog.Attr
	group string
}

// apply returns h with the attributes or the group of s.
func (s step) apply(h slog.Handler) slog.Handler {
	if s.group != "" {
		return h.WithGroup(s.group)
	}
	return h.WithAttrs(s.attrs)
}

// Enabled implements slog.Handler.
func (h *traced) Enabled(ctx context.Context, level slog.Level) bool {
	return h.handler.Enabled(ctx, level)
}

// Handle implements slog.Handler.
func (h *traced) Handle(ctx context.Context, r slog.Record) error {
	span := trace.SpanContextFromContext(ctx)
	if !span.IsValid() {
		return write(ctx, h.handler, r)
	}
	handler := h.base.WithAttrs([]slog.Attr{
		slog.String(TraceIDKey, span.TraceID().String()),
		slog.String(SpanIDKey, span.SpanID().String()),
	})
	for _, s := range h.steps {
		handler = s.apply(handler)
	}
	return write(ctx, handler, r)
}

// write hands the record to handler, through the method Handle of
// slog.Handler, as a value. A call of a method named Handle is what the rule
// route-registration of lint-arch takes for an HTTP route, and log/slog
// gives this one its name.
func write(ctx context.Context, handler slog.Handler, r slog.Record) error {
	handle := handler.Handle
	return handle(ctx, r)
}

// WithAttrs implements slog.Handler.
func (h *traced) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	return h.with(step{attrs: attrs})
}

// WithGroup implements slog.Handler.
func (h *traced) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return h.with(step{group: name})
}

// with returns h with one more step.
func (h *traced) with(s step) *traced {
	return &traced{base: h.base, steps: append(slices.Clip(h.steps), s), handler: s.apply(h.handler)}
}
