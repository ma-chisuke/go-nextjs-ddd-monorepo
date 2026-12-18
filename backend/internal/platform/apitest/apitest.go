// Package apitest is the HTTP client of the API tests. It checks every
// request and every response against the API document, so a test fails when
// the implementation and the document disagree in a way that Go types cannot
// express: a format, a limit, a required property, an undocumented status
// code, or the shape of a problem (TPL-0007, layer 4).
//
// A client sends its requests to a handler in memory (New), or over the
// network to a server that runs elsewhere, such as a service in Docker Compose
// (NewRemote). Both check the responses in the same way, and expect the id of
// the trace of the request in every problem, as the member trace_id
// (TPL-0035). New sets up the traces of the test process for that, as
// telemetry.Start does in a service (telemetrytest).
//
// Each request carries a new token of the person PersonID from the issuer
// web, for the API of the client, as the server of Next.js sends one
// (TPL-0030). PersonID has the email address Email(PersonID) and no roles;
// the client of As sends the token of another person, with the address of
// Email and roles. The handler of an API accepts these tokens when it takes
// the keys of PublicKeys, and its API document names web as a caller;
// WithoutToken and Bearer send another.
package apitest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/httpserver"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// Client sends requests to a handler in memory, or to a server over the
// network.
type Client struct {
	t      *testing.T
	router routers.Router
	// handler serves the requests in memory. Without one, the requests go to
	// the server at base, through remote.
	handler http.Handler
	base    string
	remote  *http.Client
	// signer and audience make the token of each request, in the name of
	// person, with the address of Email and roles.
	signer   *apitoken.Signer
	audience string
	person   string
	roles    []string
}

// remoteTimeout bounds one request to a server over the network.
const remoteTimeout = 10 * time.Second

// New returns a client for handler, which serves the API that doc describes,
// the API of the context audience. Its tokens are signed with the key of
// Signer for web.
func New(t *testing.T, doc *openapi3.T, handler http.Handler, audience string) *Client {
	t.Helper()
	telemetrytest.Install()
	c := newClient(t, doc, Signer(t, apitoken.Web), audience)
	c.handler = handler
	return c
}

// NewRemote returns a client for the server at baseURL, such as
// http://127.0.0.1:18081, which serves the API that doc describes, the API of
// the context audience. It sends real requests over the network, for a test
// of a running system, and fails the test when the server does not answer.
// Its tokens are signed with signer, which has the key of web that the
// running system trusts.
func NewRemote(t *testing.T, doc *openapi3.T, baseURL string, signer *apitoken.Signer, audience string) *Client {
	t.Helper()
	c := newClient(t, doc, signer, audience)
	c.base = strings.TrimSuffix(baseURL, "/")
	c.remote = &http.Client{Timeout: remoteTimeout}
	return c
}

func newClient(t *testing.T, doc *openapi3.T, signer *apitoken.Signer, audience string) *Client {
	t.Helper()
	httpserver.RegisterFormats()
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatalf("apitest: the API document has no usable routes: %v", err)
	}
	return &Client{t: t, router: router, signer: signer, audience: audience, person: PersonID}
}

// As returns a client of the same API that sends its requests in the name of
// the person with the id, the address Email(person), and the roles, such as
// a person of the staff. The clients of New and NewRemote send them as
// PersonID, who has no roles, so a test that needs a role or another person
// says so.
func (c *Client) As(person string, roles ...string) *Client {
	as := *c
	as.person, as.roles = person, roles
	return &as
}

// Response is what the handler answered.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// JSON decodes the body into v.
func (r Response) JSON(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		t.Fatalf("apitest: the body is not the expected JSON: %v\n%s", err, r.Body)
	}
}

// Raw sends a request without a body to handler and checks nothing. It is
// for the endpoints that are not operations of the API, such as the health
// check.
func Raw(handler http.Handler, method, target string) Response {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, target, nil))
	return Response{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
}

// Option changes a request before it is sent.
type Option func(*http.Request)

// Header sets a request header.
func Header(name, value string) Option {
	return func(r *http.Request) { r.Header.Set(name, value) }
}

// Do sends a request whose body is the JSON form of body (nil for no body),
// and fails the test when the response does not match the API document.
//
// The request is not checked here, because tests also send invalid requests
// on purpose; the validation middleware of the server answers those.
func (c *Client) Do(method, target string, body any, options ...Option) Response {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, ok := body.([]byte)
		if !ok {
			var err error
			if raw, err = json.Marshal(body); err != nil {
				c.t.Fatalf("apitest: cannot encode the request body: %v", err)
			}
		}
		reader = bytes.NewReader(raw)
	}
	req := c.newRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	token, err := c.signer.Person(c.audience, c.person, Email(c.person), c.roles, apitoken.Lifetime)
	if err != nil {
		c.t.Fatalf("apitest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	for _, option := range options {
		option(req)
	}
	res := c.send(req)
	c.validate(req, res)
	return res
}

func (c *Client) newRequest(method, target string, body io.Reader) *http.Request {
	c.t.Helper()
	if c.handler != nil {
		return httptest.NewRequestWithContext(context.Background(), method, target, body)
	}
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.base+target, body)
	if err != nil {
		c.t.Fatalf("apitest: cannot build the request %s %s: %v", method, target, err)
	}
	return req
}

// send passes the request to the handler, or sends it to the server.
func (c *Client) send(req *http.Request) Response {
	c.t.Helper()
	if c.handler != nil {
		rec := httptest.NewRecorder()
		c.handler.ServeHTTP(rec, req)
		return Response{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
	}
	res, err := c.remote.Do(req)
	if err != nil {
		c.t.Fatalf("apitest: %s %s: no answer from the server: %v", req.Method, req.URL, err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatalf("apitest: %s %s: cannot read the answer: %v", req.Method, req.URL, err)
	}
	return Response{Status: res.StatusCode, Header: res.Header, Body: body}
}

// validate checks the response against the operation that the request
// addressed. A request that addresses no operation has no documented
// responses; its answer must still be a problem, and a 405 names the methods
// that the URL has in Allow (RFC 9110, section 15.5.6). Every problem carries
// the id of a trace.
func (c *Client) validate(req *http.Request, res Response) {
	c.t.Helper()
	c.checkTraceID(req, res)
	route, pathParams, err := c.router.FindRoute(req)
	if err != nil {
		if ct := res.Header.Get("Content-Type"); res.Status < 400 || ct != "application/problem+json" {
			c.t.Errorf("apitest: %s %s addresses no operation, and the answer is %d %q, not a problem", req.Method, req.URL.Path, res.Status, ct)
		}
		if res.Status == http.StatusMethodNotAllowed && res.Header.Get("Allow") == "" {
			c.t.Errorf("apitest: %s %s answered 405 without the header Allow", req.Method, req.URL.Path)
		}
		return
	}
	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request:    req,
			PathParams: pathParams,
			Route:      route,
			Options: &openapi3filter.Options{
				AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
			},
		},
		Status: res.Status,
		Header: res.Header,
		Body:   io.NopCloser(bytes.NewReader(res.Body)),
		Options: &openapi3filter.Options{
			IncludeResponseStatus: true,
			MultiError:            true,
		},
	}
	if err := openapi3filter.ValidateResponse(context.Background(), input); err != nil {
		c.t.Errorf("apitest: the response of %s %s (%d) does not match the API document: %v\n%s", req.Method, req.URL.Path, res.Status, err, res.Body)
	}
}

// traceIDForm is the form of the id of a trace in a problem: 32 hexadecimal
// characters in lower case, as W3C Trace Context writes it.
var traceIDForm = regexp.MustCompile(`^[0-9a-f]{32}$`)

// checkTraceID fails the test when the response is a problem without the id
// of a trace in its member trace_id: an id of 32 hexadecimal characters that
// are not all zero (TPL-0035).
func (c *Client) checkTraceID(req *http.Request, res Response) {
	c.t.Helper()
	if res.Header.Get("Content-Type") != problem.MediaType {
		return
	}
	var answer struct {
		TraceID string `json:"trace_id"`
	}
	if err := json.Unmarshal(res.Body, &answer); err != nil ||
		!traceIDForm.MatchString(answer.TraceID) || strings.Trim(answer.TraceID, "0") == "" {
		c.t.Errorf("apitest: the problem of %s %s (%d) has no id of a trace in trace_id\n%s", req.Method, req.URL.Path, res.Status, res.Body)
	}
}
