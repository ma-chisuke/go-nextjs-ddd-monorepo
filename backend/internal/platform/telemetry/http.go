package telemetry

import (
	"context"
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
)

// Server returns handler inside the span of the server of each request, with
// the instrumentation of net/http of the OpenTelemetry project. The span
// continues the trace that the header traceparent of the request names, and
// starts a new trace without one. name gives the name of the span: the method
// and the route of the operation, such as "GET /rooms/{roomId}", never a path
// with an id in it. The route of the span comes from name and SetRoute alone:
// the pattern of a mux around Server, such as "/" for every path, is no
// route of an operation, and the instrumentation would take it for one.
func Server(handler http.Handler, name func(*http.Request) string) http.Handler {
	traced := otelhttp.NewHandler(handler, "",
		otelhttp.WithPropagators(propagator),
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string { return name(r) }),
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Pattern != "" {
			r = r.WithContext(r.Context())
			r.Pattern = ""
		}
		traced.ServeHTTP(w, r)
	})
}

// SetRoute records on the span of ctx the route of the operation that its
// request addresses, such as "/rooms/{roomId}": the attribute http.route of
// the semantic conventions.
func SetRoute(ctx context.Context, route string) {
	trace.SpanFromContext(ctx).SetAttributes(semconv.HTTPRoute(route))
}

// Client returns a copy of client in which each request has a span of the
// client, a child of the span of the context of the request, and carries its
// trace to the server in the header traceparent. The span is named after the
// method of the request.
func Client(client *http.Client) *http.Client {
	traced := *client
	traced.Transport = otelhttp.NewTransport(client.Transport, otelhttp.WithPropagators(propagator))
	return &traced
}
