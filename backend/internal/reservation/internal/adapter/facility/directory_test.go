package facility_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"go.opentelemetry.io/otel/trace"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/httpserver"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/facility"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

var roomID = domain.RoomID{0x01, 0x93, 0xa6, 0xf0, 0x7b, 0x5c, 0x7e, 0x2a, 0x9c, 0x3d, 0x1f, 0x2e, 0x3d, 0x4c, 0x5b, 0x6a}

// A room as Facility describes it.
const aoba = `{
	"id": "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a",
	"name": "Aoba",
	"capacity": 8,
	"openFrom": "09:00",
	"openUntil": "18:00",
	"timeZone": "Asia/Tokyo",
	"createdAt": "2026-11-18T09:00:00Z",
	"retiredAt": null
}`

func facilityProblem(slug string, status string) string {
	return `{"type": "https://github.com/ma-chisuke/go-nextjs-ddd-monorepo/blob/main/docs/problems/` + slug + `.md",
		"title": "A problem", "status": ` + status + `, "trace_id": "4bf92f3577b34da6a3ce929d0e0e4736"}`
}

// answer is what the stand-in for Facility answers.
type answer struct {
	status      int
	contentType string
	body        string
}

// newFacility starts a stand-in for the Facility API that gives the canned
// answer. Every request that it receives, and the canned answer itself, are
// checked against contracts/http/facility.openapi.yaml, so that the stand-in
// cannot drift from the API it stands for. Each request must carry a token
// of the process of Reservation for Facility, as the API of Facility
// verifies it.
func newFacility(t *testing.T, canned answer) string {
	t.Helper()
	router := facilityRouter(t)
	verifier := apitest.Verifier(t, "facility", "reservation")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		caller, err := verifier.Verify(token)
		if scheme != "Bearer" || err != nil || caller.Kind != apitoken.Process || caller.ID != "reservation" {
			t.Errorf("the adapter sent no token of the process of reservation for facility: %q, %+v, %v", r.Header.Get("Authorization"), caller, err)
		}
		route, params, err := router.FindRoute(r)
		if err != nil {
			t.Errorf("the adapter sent %s %s, which is not an operation of the Facility API: %v", r.Method, r.URL, err)
			w.WriteHeader(http.StatusTeapot)
			return
		}
		request := &openapi3filter.RequestValidationInput{
			Request:    r,
			PathParams: params,
			Route:      route,
			Options:    &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
		}
		if err := openapi3filter.ValidateRequest(r.Context(), request); err != nil {
			t.Errorf("the request of the adapter does not match the Facility API document: %v", err)
		}
		header := http.Header{"Content-Type": {canned.contentType}}
		if canned.status == http.StatusUnauthorized {
			header.Set("WWW-Authenticate", "Bearer")
		}
		if err := openapi3filter.ValidateResponse(r.Context(), &openapi3filter.ResponseValidationInput{
			RequestValidationInput: request,
			Status:                 canned.status,
			Header:                 header,
			Body:                   io.NopCloser(strings.NewReader(canned.body)),
			Options:                &openapi3filter.Options{IncludeResponseStatus: true, MultiError: true},
		}); err != nil {
			t.Errorf("the canned answer does not match the Facility API document: %v", err)
		}
		for name, values := range header {
			w.Header()[name] = values
		}
		w.WriteHeader(canned.status)
		_, _ = io.WriteString(w, canned.body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// facilityRouter reads the API document of Facility from the repository. It
// reads the file, not a Go package of Facility: Reservation never imports
// the code of another context (TPL-0005).
func facilityRouter(t *testing.T) routers.Router {
	t.Helper()
	httpserver.RegisterFormats()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// Walk up to the directory that holds the document itself: other files
	// of the root, such as AGENTS.md, also exist in subdirectories.
	document := filepath.Join("contracts", "http", "facility.openapi.yaml")
	for {
		if _, err := os.Stat(filepath.Join(dir, document)); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no %s above the working directory, so the repository root is unknown", document)
		}
		dir = parent
	}
	doc, err := openapi3.NewLoader().LoadFromFile(filepath.Join(dir, document))
	if err != nil {
		t.Fatal(err)
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	return router
}

func newDirectory(t *testing.T, baseURL string) *facility.Directory {
	t.Helper()
	d, err := facility.NewDirectory(facility.Config{BaseURL: baseURL, Signer: apitest.Signer(t, "reservation")})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRoom(t *testing.T) {
	t.Parallel()
	d := newDirectory(t, newFacility(t, answer{http.StatusOK, "application/json", aoba}))
	room, err := d.Room(t.Context(), roomID)
	if err != nil {
		t.Fatal(err)
	}
	if room.ID != roomID || room.Capacity != 8 || room.Hours.Opens.String() != "09:00" ||
		room.Hours.Closes.String() != "18:00" || room.TimeZone.String() != "Asia/Tokyo" {
		t.Errorf("got %+v, want room Aoba for 8 people, open from 09:00 to 18:00 in Asia/Tokyo", room)
	}
	if room.Retired() {
		t.Errorf("got the room retired at %v, want it in use", room.RetiredAt)
	}
}

// Facility says when a room was retired, and the room of Reservation is
// retired at that instant.
func TestRetiredRoom(t *testing.T) {
	t.Parallel()
	retired := strings.Replace(aoba, `"retiredAt": null`, `"retiredAt": "2026-11-20T03:00:00Z"`, 1)
	d := newDirectory(t, newFacility(t, answer{http.StatusOK, "application/json", retired}))
	room, err := d.Room(t.Context(), roomID)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, time.November, 20, 3, 0, 0, 0, time.UTC); !room.RetiredAt.Equal(want) || room.Capacity != 8 {
		t.Errorf("got %+v, want room Aoba retired at %v", room, want)
	}
}

func TestRoomFailures(t *testing.T) {
	t.Parallel()
	withZone := func(zone string) string {
		return strings.Replace(aoba, "Asia/Tokyo", zone, 1)
	}
	tests := []struct {
		name   string
		answer answer
		want   error
	}{
		{"no room has the id", answer{http.StatusNotFound, "application/problem+json", facilityProblem("room-not-found", "404")}, app.ErrUnknownRoom},
		{"the URL is not that of the API", answer{http.StatusNotFound, "application/problem+json", facilityProblem("not-found", "404")}, app.ErrRoomsUnavailable},
		{"Facility refuses the token", answer{http.StatusUnauthorized, "application/problem+json", facilityProblem("unauthenticated", "401")}, app.ErrRoomsUnavailable},
		{"Facility fails", answer{http.StatusInternalServerError, "application/problem+json", facilityProblem("internal-error", "500")}, app.ErrRoomsUnavailable},
		{"Facility refuses the request", answer{http.StatusUnprocessableEntity, "application/problem+json", facilityProblem("validation-error", "422")}, app.ErrRoomsUnavailable},
		{"the time zone is not known here", answer{http.StatusOK, "application/json", withZone("Mars/Olympus")}, app.ErrRoomsUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := newDirectory(t, newFacility(t, tt.answer)).Room(t.Context(), roomID)
			if !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
		})
	}
}

// A request to Facility continues the trace of the request of Reservation
// that asks: it has a span of the client, a child of the span of its
// context, and carries that span to Facility in the header traceparent
// (TPL-0035).
func TestRoomCarriesTheTraceToFacility(t *testing.T) {
	t.Parallel()
	heard := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		heard <- r.Header.Get("traceparent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, aoba)
	}))
	t.Cleanup(server.Close)
	ctx, span := telemetrytest.Start(t, "book a room")
	if _, err := newDirectory(t, server.URL).Room(ctx, roomID); err != nil {
		t.Fatal(err)
	}
	span.End()
	request := span.SpanContext()
	got := <-heard
	clients := telemetrytest.Named(request.TraceID(), "GET")
	if len(clients) != 1 {
		t.Fatalf("the trace has %d spans GET of the client, want 1; Facility heard the traceparent %q", len(clients), got)
	}
	client := clients[0]
	if client.Parent.SpanID() != request.SpanID() || client.SpanKind != trace.SpanKindClient {
		t.Errorf("the span of the client has the parent %s and the kind %s, want %s and client", client.Parent.SpanID(), client.SpanKind, request.SpanID())
	}
	want := "00-" + request.TraceID().String() + "-" + client.SpanContext.SpanID().String() + "-01"
	if got != want {
		t.Errorf("Facility heard the traceparent %q, want %q: the trace of the request, from the span of the client", got, want)
	}
}

func TestRoomWhenFacilityIsAway(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	_, err := newDirectory(t, url).Room(t.Context(), roomID)
	if !errors.Is(err, app.ErrRoomsUnavailable) {
		t.Errorf("got %v, want app.ErrRoomsUnavailable", err)
	}
}

func TestRoomWhenFacilityHangs(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	d, err := facility.NewDirectory(facility.Config{BaseURL: server.URL, Timeout: 50 * time.Millisecond, Signer: apitest.Signer(t, "reservation")})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = d.Room(context.Background(), roomID)
	if !errors.Is(err, app.ErrRoomsUnavailable) {
		t.Errorf("got %v, want app.ErrRoomsUnavailable", err)
	}
	if waited := time.Since(start); waited > 2*time.Second {
		t.Errorf("the lookup waited %s, longer than its timeout", waited)
	}
}

func TestNewDirectoryNeedsAnAbsoluteURL(t *testing.T) {
	t.Parallel()
	for _, url := range []string{"", "facility:8080", "/rooms", "http://"} {
		if _, err := facility.NewDirectory(facility.Config{BaseURL: url, Signer: apitest.Signer(t, "reservation")}); err == nil {
			t.Errorf("the base URL %q was accepted", url)
		}
	}
}

func TestNewDirectoryNeedsASigner(t *testing.T) {
	t.Parallel()
	if _, err := facility.NewDirectory(facility.Config{BaseURL: "http://facility:8080"}); err == nil {
		t.Error("a directory without a signer was accepted: Facility would refuse every request")
	}
}

// A Facility that does not answer leaves the request of Reservation time to
// answer 503: the directory takes a timeout of at most half of the time that
// the server gives a request, the default included (TPL-0033).
func TestTheTimeoutLeavesTheRequestTimeToAnswer(t *testing.T) {
	t.Parallel()
	half := httpserver.WriteTimeout / 2
	for _, timeout := range []time.Duration{0, facility.DefaultTimeout, half} {
		if _, err := facility.NewDirectory(facility.Config{BaseURL: "http://facility:8080", Signer: apitest.Signer(t, "reservation"), Timeout: timeout}); err != nil {
			t.Errorf("the timeout %s was refused: %v", timeout, err)
		}
	}
	for _, timeout := range []time.Duration{half + time.Nanosecond, httpserver.WriteTimeout} {
		_, err := facility.NewDirectory(facility.Config{BaseURL: "http://facility:8080", Signer: apitest.Signer(t, "reservation"), Timeout: timeout})
		if err == nil || !strings.Contains(err.Error(), "half of the "+httpserver.WriteTimeout.String()+" that the server gives a request") {
			t.Errorf("the timeout %s, more than half of the %s that the server gives a request, got %v", timeout, httpserver.WriteTimeout, err)
		}
	}
	if facility.MaxTimeout != half {
		t.Errorf("MaxTimeout is %s, want %s, half of httpserver.WriteTimeout", facility.MaxTimeout, half)
	}
}
