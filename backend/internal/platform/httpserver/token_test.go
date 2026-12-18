package httpserver

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/golang-jwt/jwt/v5"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem"
)

// tokenKeys are the keys of the tests of the tokens, made in the test: two
// keys of web, the one that signs and the one that it replaces, one of the
// context reservation, and one that no issuer has.
type tokenKeys struct {
	web, webBefore, reservation, stranger *ecdsa.PrivateKey
}

func newTokenKeys(t *testing.T) tokenKeys {
	t.Helper()
	key := func() *ecdsa.PrivateKey {
		k, err := apitoken.NewKey()
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	return tokenKeys{web: key(), webBefore: key(), reservation: key(), stranger: key()}
}

// verifier is the verifier of the API of facility in the tests: it accepts
// web, which speaks for people, with two keys, and the process of
// reservation.
func (k tokenKeys) verifier(t *testing.T) *apitoken.Verifier {
	t.Helper()
	v, err := apitoken.NewVerifier("facility",
		apitoken.Issuer{Name: apitoken.Web, Keys: []*ecdsa.PublicKey{&k.web.PublicKey, &k.webBefore.PublicKey}},
		apitoken.Issuer{Name: "reservation", Keys: []*ecdsa.PublicKey{&k.reservation.PublicKey}},
	)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// tokensHandler returns the handler of testdata/tokens.openapi.yaml, whose
// operations write the caller that they find in the context of the request,
// and the access log of the handler.
func tokensHandler(t *testing.T, keys tokenKeys) (http.Handler, *bytes.Buffer) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("testdata/tokens.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	writeCaller := func(w http.ResponseWriter, r *http.Request) {
		caller, ok := apitoken.CallerFrom(r.Context())
		if !ok {
			_, _ = w.Write([]byte("nobody"))
			return
		}
		_ = json.NewEncoder(w).Encode(seenCaller{Kind: string(caller.Kind), ID: caller.ID, Email: caller.Email, Roles: caller.Roles})
	}
	handler, err := NewHandler(doc, keys.verifier(t), slog.New(slog.NewJSONHandler(&log, nil)), func(mux *http.ServeMux) {
		mux.HandleFunc("GET /caller", writeCaller)
		mux.HandleFunc("GET /open", writeCaller)
	})
	if err != nil {
		t.Fatal(err)
	}
	return handler, &log
}

// seenCaller is the caller that an operation of the tests found.
type seenCaller struct {
	Kind  string   `json:"kind"`
	ID    string   `json:"id"`
	Email string   `json:"email"`
	Roles []string `json:"roles"`
}

// address is the email address of the person of the valid claims. No log
// holds it: it is personal data.
const address = "person-1@example.com"

// claims are the claims of a valid token of web for facility, signed now.
func claims(now time.Time) jwt.MapClaims {
	return jwt.MapClaims{
		"iss":   "web",
		"aud":   "facility",
		"sub":   "person-1",
		"email": address,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Minute).Unix(),
		"roles": []string{"staff"},
	}
}

// with returns a copy of c with the claim set, or removed when value is nil.
func with(c jwt.MapClaims, name string, value any) jwt.MapClaims {
	changed := jwt.MapClaims{}
	for k, v := range c {
		changed[k] = v
	}
	if value == nil {
		delete(changed, name)
	} else {
		changed[name] = value
	}
	return changed
}

// mint signs the claims with the method and the key as they are: also the
// tokens that no signer of the platform would make.
func mint(t *testing.T, method jwt.SigningMethod, key any, c jwt.MapClaims) string {
	t.Helper()
	token, err := jwt.NewWithClaims(method, c).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func get(t *testing.T, handler http.Handler, target string, authorization ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	for _, value := range authorization {
		req.Header.Add("Authorization", value)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestARequestWithoutAValidTokenIsRefused(t *testing.T) {
	keys := newTokenKeys(t)
	now := time.Now()
	valid := claims(now)
	es256 := func(key *ecdsa.PrivateKey, c jwt.MapClaims) string {
		return mint(t, jwt.SigningMethodES256, key, c)
	}
	publicPEM, err := apitoken.MarshalPublicKey(&keys.web.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	process := with(with(valid, "iss", "reservation"), "sub", "reservation")

	tests := []struct {
		name          string
		authorization []string
		// reason is part of what the log says.
		reason string
	}{
		{"no header Authorization", nil, "not one"},
		{"two headers Authorization", []string{"Bearer " + es256(keys.web, valid), "Bearer " + es256(keys.web, valid)}, "not one"},
		{"a scheme other than Bearer", []string{"Basic d2ViOnNlY3JldA=="}, "bearer"},
		{"Bearer without a token", []string{"Bearer "}, "no token"},
		{"a token that does not parse", []string{"Bearer not.a.token"}, "malformed"},
		{"a signature by a key that no issuer has", []string{"Bearer " + es256(keys.stranger, valid)}, "signature is invalid"},
		{"a signature by the key of another issuer", []string{"Bearer " + es256(keys.web, process)}, "signature is invalid"},
		{"the algorithm none", []string{"Bearer " + mint(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid)}, "signing method none is invalid"},
		{"HS256 with the public key as its secret", []string{"Bearer " + mint(t, jwt.SigningMethodHS256, []byte(publicPEM), valid)}, "signing method HS256 is invalid"},
		{"RS256", []string{"Bearer " + mint(t, jwt.SigningMethodRS256, rsaKey, valid)}, "signing method RS256 is invalid"},
		{"an issuer that the API does not trust", []string{"Bearer " + es256(keys.web, with(valid, "iss", "intruder"))}, "not one that the API trusts"},
		{"no issuer", []string{"Bearer " + es256(keys.web, with(valid, "iss", nil))}, "not one that the API trusts"},
		{"another audience", []string{"Bearer " + es256(keys.web, with(valid, "aud", "reservation"))}, "audience"},
		{"two audiences", []string{"Bearer " + es256(keys.web, with(valid, "aud", []string{"facility", "reservation"}))}, "2 audiences"},
		{"no audience", []string{"Bearer " + es256(keys.web, with(valid, "aud", nil))}, "aud"},
		{"no exp", []string{"Bearer " + es256(keys.web, with(valid, "exp", nil))}, "exp"},
		{"an exp that has passed", []string{"Bearer " + es256(keys.web, with(valid, "exp", now.Add(-time.Minute).Unix()))}, "expired"},
		{"an iat beyond the leeway ahead", []string{"Bearer " + es256(keys.web, with(with(valid, "iat", now.Add(2*time.Minute).Unix()), "exp", now.Add(3*time.Minute).Unix()))}, "used before issued"},
		{"no sub", []string{"Bearer " + es256(keys.web, with(valid, "sub", nil))}, "no subject"},
		{"an empty sub", []string{"Bearer " + es256(keys.web, with(valid, "sub", ""))}, "no subject"},
		{"a token of a person without an email address", []string{"Bearer " + es256(keys.web, with(valid, "email", nil))}, "names no email address"},
		{"a token of a person with an empty email address", []string{"Bearer " + es256(keys.web, with(valid, "email", ""))}, "names no email address"},
		{"an email address that is not a string", []string{"Bearer " + es256(keys.web, with(valid, "email", []string{address}))}, "malformed"},
		{"a token of a process that names another subject", []string{"Bearer " + es256(keys.reservation, with(process, "sub", "person-1"))}, "names another subject"},
		{"roles that are not a list of strings", []string{"Bearer " + es256(keys.web, with(valid, "roles", "staff"))}, "malformed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, log := tokensHandler(t, keys)
			rec := get(t, handler, "/caller", tt.authorization...)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("got status %d, want 401\n%s", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("got WWW-Authenticate %q, want Bearer", got)
			}
			if got := rec.Header().Get("Content-Type"); got != problem.MediaType {
				t.Errorf("got the content type %q, want %q", got, problem.MediaType)
			}
			var p problem.Problem
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
			if p.Type != problem.Unauthenticated.URI() || p.Status != http.StatusUnauthorized {
				t.Errorf("got the problem %+v, want unauthenticated", p)
			}
			if strings.Contains(rec.Body.String(), tt.reason) {
				t.Errorf("the answer tells why: %s", rec.Body)
			}
			if !strings.Contains(log.String(), "the request has no valid token") || !strings.Contains(log.String(), tt.reason) {
				t.Errorf("the log does not say %q:\n%s", tt.reason, log)
			}
			for _, value := range tt.authorization {
				if _, token, _ := strings.Cut(value, " "); len(token) > 8 && strings.Contains(log.String(), token) {
					t.Errorf("the log holds the token:\n%s", log)
				}
			}
			if strings.Contains(log.String(), `"actor_kind"`) || strings.Contains(log.String(), `"actor_id"`) {
				t.Errorf("the access log names a caller:\n%s", log)
			}
			if strings.Contains(log.String(), address) {
				t.Errorf("the log holds the email address of the person:\n%s", log)
			}
		})
	}
}

func TestAValidTokenNamesTheCaller(t *testing.T) {
	keys := newTokenKeys(t)
	now := time.Now()
	valid := claims(now)
	process := with(with(valid, "iss", "reservation"), "sub", "reservation")
	es256 := func(key *ecdsa.PrivateKey, c jwt.MapClaims) string {
		return mint(t, jwt.SigningMethodES256, key, c)
	}
	tests := []struct {
		name          string
		authorization string
		want          apitoken.Caller
	}{
		{"a person, with the key of web that signs", "Bearer " + es256(keys.web, valid),
			apitoken.Caller{Kind: apitoken.Person, ID: "person-1", Email: address, Roles: []string{"staff"}}},
		{"a person, with the key of web that the other replaces", "Bearer " + es256(keys.webBefore, valid),
			apitoken.Caller{Kind: apitoken.Person, ID: "person-1", Email: address, Roles: []string{"staff"}}},
		{"a person without roles", "Bearer " + es256(keys.web, with(valid, "roles", nil)),
			apitoken.Caller{Kind: apitoken.Person, ID: "person-1", Email: address, Roles: []string{}}},
		{"a person, with the scheme in lower case", "bearer " + es256(keys.web, valid),
			apitoken.Caller{Kind: apitoken.Person, ID: "person-1", Email: address, Roles: []string{"staff"}}},
		{"a person, with an iat a little ahead", "Bearer " + es256(keys.web, with(valid, "iat", now.Add(5*time.Second).Unix())),
			apitoken.Caller{Kind: apitoken.Person, ID: "person-1", Email: address, Roles: []string{"staff"}}},
		{"a person, with an audience in a list of one", "Bearer " + es256(keys.web, with(valid, "aud", []string{"facility"})),
			apitoken.Caller{Kind: apitoken.Person, ID: "person-1", Email: address, Roles: []string{"staff"}}},
		{"the process of reservation, whose address and roles mean nothing", "Bearer " + es256(keys.reservation, process),
			apitoken.Caller{Kind: apitoken.Process, ID: "reservation", Roles: []string{}}},
		{"the process of reservation, without an address", "Bearer " + es256(keys.reservation, with(process, "email", nil)),
			apitoken.Caller{Kind: apitoken.Process, ID: "reservation", Roles: []string{}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, log := tokensHandler(t, keys)
			rec := get(t, handler, "/caller", tt.authorization)
			if rec.Code != http.StatusOK {
				t.Fatalf("got status %d, want 200\n%s\n%s", rec.Code, rec.Body, log)
			}
			var got seenCaller
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("the operation found no caller: %s", rec.Body)
			}
			if got.Kind != string(tt.want.Kind) || got.ID != tt.want.ID || got.Email != tt.want.Email ||
				strings.Join(got.Roles, ",") != strings.Join(tt.want.Roles, ",") || got.Roles == nil {
				t.Errorf("got the caller %+v, want %+v", got, tt.want)
			}
			// The caller is the actor of the use cases of the request, under
			// the names of the table of TPL-0035.
			var record struct {
				Msg       string `json:"msg"`
				ActorKind string `json:"actor_kind"`
				ActorID   string `json:"actor_id"`
			}
			if err := json.Unmarshal(log.Bytes(), &record); err != nil {
				t.Fatalf("the access log is not one record: %v\n%s", err, log)
			}
			kinds := map[apitoken.CallerKind]string{apitoken.Person: logging.ActorPerson, apitoken.Process: logging.ActorProcess}
			if record.Msg != "request" || record.ActorKind != kinds[tt.want.Kind] || record.ActorID != tt.want.ID {
				t.Errorf("the access log does not name the caller %s %s:\n%s", tt.want.Kind, tt.want.ID, log)
			}
			// The kind and the id alone: the address is personal data.
			if strings.Contains(log.String(), address) {
				t.Errorf("the access log holds the email address of the caller:\n%s", log)
			}
		})
	}
}

func TestAnOpenOperationNeedsNoToken(t *testing.T) {
	handler, _ := tokensHandler(t, newTokenKeys(t))
	rec := get(t, handler, "/open")
	if rec.Code != http.StatusOK || rec.Body.String() != "nobody" {
		t.Errorf("got %d %s, want 200 without a caller", rec.Code, rec.Body)
	}
}

func TestTheTokenComesBeforeTheRestOfTheRequest(t *testing.T) {
	handler, _ := tokensHandler(t, newTokenKeys(t))
	// A parameter that cannot be read, without a token: the answer tells
	// nothing about the parameters to a caller without a token.
	if rec := get(t, handler, "/caller?limit=many"); rec.Code != http.StatusUnauthorized {
		t.Errorf("got status %d, want 401\n%s", rec.Code, rec.Body)
	}
	// What is not an operation of the document is answered without a token.
	if rec := get(t, handler, "/elsewhere"); rec.Code != http.StatusNotFound {
		t.Errorf("GET /elsewhere: got status %d, want 404\n%s", rec.Code, rec.Body)
	}
	if rec := get(t, handler, HealthPath); rec.Code != http.StatusNoContent {
		t.Errorf("GET %s: got status %d, want 204", HealthPath, rec.Code)
	}
}

func TestAnAPINeverStartsOpen(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("testdata/tokens.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewHandler(doc, nil, slog.New(slog.DiscardHandler), func(*http.ServeMux) {}); err == nil {
		t.Error("NewHandler accepted no verifier")
	}
}
