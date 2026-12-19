package telemetry_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// histogram returns the data points of the histogram with the name that the
// test process recorded, for every test of the process.
func histogram(t *testing.T, name string) []metricdata.HistogramDataPoint[float64] {
	t.Helper()
	m, ok := telemetrytest.Metric(t, name)
	if !ok {
		t.Fatalf("the process recorded no %s", name)
	}
	data, ok := m.Data.(metricdata.Histogram[float64])
	if !ok || m.Unit != "s" {
		t.Fatalf("%s is a %T in %q, want a histogram in seconds", name, m.Data, m.Unit)
	}
	return data.DataPoints
}

// withValue returns the data points whose attribute key has the value.
func withValue(points []metricdata.HistogramDataPoint[float64], key attribute.Key, value string) []metricdata.HistogramDataPoint[float64] {
	var found []metricdata.HistogramDataPoint[float64]
	for _, p := range points {
		if v, ok := p.Attributes.Value(key); ok && v.String() == value {
			found = append(found, p)
		}
	}
	return found
}

// attributes returns the attributes of the data point as key=value, sorted.
func attributes(p metricdata.HistogramDataPoint[float64]) []string {
	var out []string
	for _, kv := range p.Attributes.ToSlice() {
		out = append(out, fmt.Sprintf("%s=%s", kv.Key, kv.Value.String()))
	}
	slices.Sort(out)
	return out
}

// holdsNone fails the test when an attribute of a data point holds one of
// the values, such as the id in a path.
func holdsNone(t *testing.T, points []metricdata.HistogramDataPoint[float64], values ...string) {
	t.Helper()
	for _, p := range points {
		for _, attr := range attributes(p) {
			for _, v := range values {
				if strings.Contains(attr, v) {
					t.Errorf("the attribute %s holds %q", attr, v)
				}
			}
		}
	}
}

// The duration of each request that an API serves is recorded by the route
// of its operation, and never by its path, which holds an id; a request
// without a route, such as one for a path that the API does not have, has
// none (TPL-0035).
func TestTheMetricsOfARequestNameItsRouteAndNotItsPath(t *testing.T) {
	telemetrytest.Install()
	served := telemetry.Server(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/metered/") {
			telemetry.SetRoute(r.Context(), "/metered/{meteredId}")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}), func(r *http.Request) string { return r.Method })
	for _, path := range []string{"/metered/id-4e1b", "/unknown-path-77c2"} {
		served.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodDelete, path, nil))
	}

	points := histogram(t, "http.server.request.duration")
	routed := withValue(points, "http.route", "/metered/{meteredId}")
	if len(routed) != 1 || routed[0].Count != 1 {
		t.Fatalf("the requests of the route have %d data points, want 1 with 1 request; all: %v", len(routed), points)
	}
	want := []string{"http.request.method=DELETE", "http.response.status_code=204", "http.route=/metered/{meteredId}"}
	if got := attributes(routed[0]); !containsAll(got, want) {
		t.Errorf("the request of the route has the attributes %q, want %q among them", got, want)
	}
	unrouted := withValue(withValue(points, "http.request.method", http.MethodDelete), "http.response.status_code", "404")
	for _, p := range unrouted {
		if _, ok := p.Attributes.Value("http.route"); ok {
			t.Errorf("a request without a route has the attributes %q", attributes(p))
		}
	}
	holdsNone(t, points, "id-4e1b", "unknown-path-77c2")
}

// The duration of each call to another API is recorded by its method, the
// server, and the status, and never by its path.
func TestTheMetricsOfACallNameTheServerAndNotThePath(t *testing.T) {
	telemetrytest.Install()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(server.Close)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, server.URL+"/called/id-90c3", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := telemetry.Client(&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()

	points := histogram(t, "http.client.request.duration")
	called := withValue(withValue(points, "http.request.method", http.MethodPut), "http.response.status_code", "202")
	if len(called) != 1 {
		t.Fatalf("the calls have %d data points of PUT and 202, want 1; all: %v", len(called), points)
	}
	if _, ok := called[0].Attributes.Value("server.address"); !ok {
		t.Errorf("the call has the attributes %q, want server.address among them", attributes(called[0]))
	}
	holdsNone(t, points, "id-90c3")
}

// The handling of each event is recorded in messaging.process.duration by the
// queue and the type of the event, with the type of the error when it
// failed, and never with an id of the event.
func TestTheMetricsOfAnEventNameItsTypeAndHowItEnded(t *testing.T) {
	telemetrytest.Install()
	handling, err := telemetry.NewHandling("metered-queue")
	if err != nil {
		t.Fatal(err)
	}
	e := newEvent(t)
	handling.Record(t.Context(), e, 20*time.Millisecond, nil)
	handling.Record(t.Context(), e, 30*time.Millisecond, fmt.Errorf("the mail server is away: %w", errAway))
	handling.Record(t.Context(), e, 40*time.Millisecond, errAway)

	points := withValue(histogram(t, "messaging.process.duration"), "messaging.destination.name", "metered-queue")
	byAttributes := map[string]uint64{}
	for _, p := range points {
		byAttributes[strings.Join(attributes(p), " ")] = p.Count
	}
	common := "cloudevents.event_type=" + orderTaken + " messaging.destination.name=metered-queue messaging.operation.name=process messaging.system.name=aws.sqs"
	want := map[string]uint64{
		common: 1,
		"cloudevents.event_type=" + orderTaken + " error.type=*errors.errorString messaging.destination.name=metered-queue messaging.operation.name=process messaging.system.name=aws.sqs": 2,
	}
	if len(byAttributes) != len(want) {
		t.Errorf("the handling has the data points %v, want %v", byAttributes, want)
	}
	for attrs, n := range want {
		if byAttributes[attrs] != n {
			t.Errorf("the handling has %d events with %q, want %d; all: %v", byAttributes[attrs], attrs, n, byAttributes)
		}
	}
	holdsNone(t, points, e.ID.String(), e.FactID.String(), e.Subject)
}

// errAway is an error of a handler.
var errAway = errors.New("away")

// containsAll reports whether got holds each of want.
func containsAll(got, want []string) bool {
	for _, w := range want {
		if !slices.Contains(got, w) {
			return false
		}
	}
	return true
}
