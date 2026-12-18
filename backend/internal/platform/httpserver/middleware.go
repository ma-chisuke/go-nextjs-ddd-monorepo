package httpserver

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem"
)

// statusRecorder remembers the status code that a handler wrote.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader remembers the status code and passes it on.
func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Write passes the body on. A handler that writes a body without a status
// code answers 200.
func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// requestRecord is what the access log learns about a request from the
// middleware inside it: the verified caller, which ValidateRequests notes.
type requestRecord struct {
	caller *apitoken.Caller
}

type requestRecordKey struct{}

// noteCaller notes the verified caller of the request for its record in the
// access log.
func noteCaller(ctx context.Context, caller apitoken.Caller) {
	if record, ok := ctx.Value(requestRecordKey{}).(*requestRecord); ok {
		record.caller = &caller
	}
}

// AccessLog writes one log record per request: its method, its path without
// the query, its status, and its duration, and never a header, such as the
// token, or the body. A request whose token was verified records its caller
// as well, who is the actor of the use cases that it runs (TPL-0030): its
// kind, person or process, in actor_kind, and the id of the person or the
// name of the context in actor_id, which are no personal data beyond an id
// (TPL-0035).
func AccessLog(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w}
			record := &requestRecord{}
			next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), requestRecordKey{}, record)))
			attrs := []slog.Attr{
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", rec.status),
				slog.Duration("duration", time.Since(start)),
			}
			if record.caller != nil {
				attrs = append(attrs,
					slog.String(logging.ActorKindKey, string(record.caller.Kind)),
					slog.String(logging.ActorIDKey, record.caller.ID),
				)
			}
			logger.LogAttrs(r.Context(), slog.LevelInfo, "request", attrs...)
		})
	}
}

// Recover turns a panic in a handler into an internal error problem and logs
// the panic with its stack. The response says nothing about the cause.
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			defer func() {
				if v := recover(); v != nil {
					logger.ErrorContext(ctx, "panic in a handler",
						slog.Any("panic", v),
						slog.String("stack", string(debug.Stack())),
					)
					problem.Write(ctx, w, problem.New(problem.InternalError, ""))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// RequestError is the handler that the generated strict server calls when it
// cannot read a request: a parameter or a body that does not decode.
func RequestError(w http.ResponseWriter, r *http.Request, err error) {
	problem.Write(r.Context(), w, problem.New(problem.MalformedRequest, err.Error()))
}

// ResponseError returns the handler that the generated strict server calls
// when an operation returns an error. A problem is written as it is. Any
// other error is logged and becomes an internal error.
func ResponseError(logger *slog.Logger) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		p, ok := problem.From(err)
		if !ok {
			logger.ErrorContext(r.Context(), "operation failed", slog.Any("error", err))
		}
		problem.Write(r.Context(), w, p)
	}
}
