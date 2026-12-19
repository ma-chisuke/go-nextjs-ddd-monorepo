package httpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/golang-jwt/jwt/v5"
)

// notesHandler returns the handler of testdata/notes.openapi.yaml, whose
// operation answers, fails, or panics, as the body asks, and the log of the
// handler.
func notesHandler(t *testing.T, keys tokenKeys) (http.Handler, *bytes.Buffer) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("testdata/notes.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&log, nil))
	handler, err := NewHandler(doc, keys.verifier(t), logger, func(mux *http.ServeMux) {
		mux.HandleFunc("POST /notes", func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Then string `json:"then"`
			}
			raw, err := io.ReadAll(r.Body)
			if err != nil || json.Unmarshal(raw, &body) != nil {
				t.Errorf("the handler cannot read the body %q: %v", raw, err)
			}
			switch body.Then {
			case "fail":
				ResponseError(logger)(w, r, errors.New("the store does not answer"))
			case "panic":
				panic("the handler broke")
			default:
				w.WriteHeader(http.StatusNoContent)
			}
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return handler, &log
}

// No line holds the token of a request, its query, or its body, whether the
// request was answered, refused for its token, failed, or panicked: the
// access log names the path and the caller alone, and the lines of a failure
// the error and the stack (TPL-0035).
func TestTheLogHoldsNoTokenQueryOrBody(t *testing.T) {
	keys := newTokenKeys(t)
	now := time.Now()
	valid := mint(t, jwt.SigningMethodES256, keys.web, claims(now))
	expired := mint(t, jwt.SigningMethodES256, keys.web, with(claims(now), "exp", now.Add(-time.Hour).Unix()))
	const (
		inQuery = "query-secret-6c1f"
		inBody  = "body-secret-93ad"
	)
	tests := []struct {
		name   string
		token  string
		then   string
		status int
		// line is a line that the log must hold, to show that it was written.
		line string
	}{
		{"answered", valid, "answer", http.StatusNoContent, `"msg":"request"`},
		{"refused for its token", expired, "answer", http.StatusUnauthorized, `"msg":"the request has no valid token"`},
		{"failed", valid, "fail", http.StatusInternalServerError, `"msg":"operation failed"`},
		{"panicked", valid, "panic", http.StatusInternalServerError, `"msg":"panic in a handler"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, log := notesHandler(t, keys)
			body := `{"text": "` + inBody + `", "then": "` + tt.then + `"}`
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/notes?tag="+inQuery, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+tt.token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.status {
				t.Fatalf("got status %d, want %d\n%s", rec.Code, tt.status, rec.Body)
			}
			if !strings.Contains(log.String(), tt.line) {
				t.Fatalf("the log has no line %s:\n%s", tt.line, log)
			}
			for what, secret := range map[string]string{
				"the token": tt.token, "the signature of the token": tt.token[strings.LastIndex(tt.token, ".")+1:],
				"the query": inQuery, "the body": inBody, "the email address of the caller": address,
			} {
				if strings.Contains(log.String(), secret) {
					t.Errorf("the log holds %s:\n%s", what, log)
				}
			}
		})
	}
}
