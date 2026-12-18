// Package httpserver runs the HTTP API of one bounded context: the server and
// its shutdown, the middleware every API shares, and the health check.
package httpserver

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
)

// Routes registers the operations of an API on mux. The generated code of
// each context provides it (HandlerFromMux), so that no operation exists
// outside the API document (TPL-0007).
type Routes func(mux *http.ServeMux)

// NewHandler returns the handler of one API: the generated routes behind
// request validation, which verifies the token of each request with
// verifier, with the access log and panic recovery around them, all inside
// the span of the server of the request (TPL-0035), and the health check
// next to them. Only the operations of doc need a token; the health check
// needs none.
func NewHandler(doc *openapi3.T, verifier *apitoken.Verifier, logger *slog.Logger, routes Routes) (http.Handler, error) {
	validate, err := ValidateRequests(doc, verifier, logger)
	if err != nil {
		return nil, err
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		return nil, err
	}
	api := http.NewServeMux()
	routes(api)

	root := http.NewServeMux()
	// The health check is not an operation of the API: it belongs to the
	// platform that runs the service. It answers without touching the
	// database, so that it never keeps a paused database awake (TPL-0016).
	// Docker Compose and ECS call it every few seconds, so it stays out of
	// the access log, and makes no span.
	handleHealth(root)
	// The span is outermost, so that the access log, a panic, and every
	// problem carry the ids of the trace of the request.
	root.Handle("/", telemetry.Server(AccessLog(logger)(Recover(logger)(validate(api))), spanName(router)))
	return root, nil
}

// spanName returns the name of the span of the server of a request: the
// method and the route of the operation that it addresses in the API
// document, such as "GET /rooms/{roomId}", or the method alone for a request
// that addresses no operation. A method that HTTP does not define is named
// "HTTP", as the semantic conventions of OpenTelemetry say, so that a
// made-up method makes no name of its own.
func spanName(router routers.Router) func(*http.Request) string {
	return func(r *http.Request) string {
		method := r.Method
		if !slices.Contains(methods, method) {
			method = "HTTP"
		}
		if route, _, err := router.FindRoute(r); err == nil {
			return method + " " + route.Path
		}
		return method
	}
}

// handleHealth serves the health check on mux.
func handleHealth(mux *http.ServeMux) {
	mux.HandleFunc("GET "+HealthPath, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

// Server timeouts. A slow or stalled client must not hold a connection open.
// shutdownTimeout is how long Run lets the requests in flight finish; keep it
// below the time that ECS lets a task stop (stop_timeout in
// infra/modules/context-service, 60 seconds).
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 20 * time.Second
)

// WriteTimeout is the time that the server gives a request to answer,
// counted from the moment that it has read the headers of the request: a
// response that is not written by then never reaches the client. The context
// of a request carries no deadline, so a handler does not see this bound. A
// context that calls another context in a request bounds the call well
// below it, so that it can still answer when the other does not (TPL-0033).
const WriteTimeout = 30 * time.Second

// Run serves handler on addr until ctx is canceled, then lets requests in
// flight finish before it returns.
func Run(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      WriteTimeout,
		IdleTimeout:       idleTimeout,
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}
	failed := make(chan error, 1)
	go func() {
		logger.InfoContext(ctx, "listening", slog.String("addr", addr))
		failed <- srv.ListenAndServe()
	}()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	logger.InfoContext(ctx, "shutting down")
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(stop); err != nil {
		return err
	}
	if err := <-failed; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
