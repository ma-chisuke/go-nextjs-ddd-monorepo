package apitest_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/httpserver"
)

// handler serves the API of testdata/things.openapi.yaml.
func handler(t *testing.T) (*openapi3.T, http.Handler) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("testdata/things.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	h, err := httpserver.NewHandler(doc, apitest.Verifier(t, "things"), slog.New(slog.DiscardHandler), func(mux *http.ServeMux) {
		mux.HandleFunc("GET /things/lamp", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"lamp"}`))
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return doc, h
}

func TestInMemoryAndRemoteClientsAgree(t *testing.T) {
	doc, h := handler(t)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	clients := map[string]*apitest.Client{
		"in memory": apitest.New(t, doc, h, "things"),
		"remote":    apitest.NewRemote(t, doc, srv.URL+"/", apitest.Signer(t, apitoken.Web), "things"),
	}
	for name, client := range clients {
		res := client.Do(http.MethodGet, "/things/lamp", nil)
		var thing struct {
			Name string `json:"name"`
		}
		res.JSON(t, &thing)
		if res.Status != http.StatusOK || thing.Name != "lamp" {
			t.Errorf("%s: got %d %+v, want 200 with the name lamp", name, res.Status, thing)
		}
	}
}

func TestTheClientSendsATokenOfAPerson(t *testing.T) {
	doc, h := handler(t)
	client := apitest.New(t, doc, h, "things")
	if res := client.Do(http.MethodGet, "/things/lamp", nil, apitest.WithoutToken()); res.Status != http.StatusUnauthorized {
		t.Errorf("without a token: got %d, want 401", res.Status)
	}
	other, err := apitest.Signer(t, apitoken.Web).Person("lamps", apitest.PersonID, apitest.Email(apitest.PersonID), nil, apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	if res := client.Do(http.MethodGet, "/things/lamp", nil, apitest.Bearer(other)); res.Status != http.StatusUnauthorized {
		t.Errorf("with a token for another API: got %d, want 401", res.Status)
	}
	mine, err := apitest.Signer(t, apitoken.Web).Person("things", "someone", "someone@example.com", []string{"staff"}, apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	if res := client.Do(http.MethodGet, "/things/lamp", nil, apitest.Bearer(mine)); res.Status != http.StatusOK {
		t.Errorf("with a token of another person: got %d, want 200", res.Status)
	}
}

// The client sends the token of PersonID, who has no roles, and the client of
// As the token of the person that it names, with the roles; each person has
// the address of Email.
func TestTheClientOfAsSendsAnotherPerson(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("testdata/things.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var seen []apitoken.Caller
	h, err := httpserver.NewHandler(doc, apitest.Verifier(t, "things"), slog.New(slog.DiscardHandler), func(mux *http.ServeMux) {
		mux.HandleFunc("GET /things/lamp", func(w http.ResponseWriter, r *http.Request) {
			caller, _ := apitoken.CallerFrom(r.Context())
			seen = append(seen, caller)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"lamp"}`))
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	client := apitest.New(t, doc, h, "things")
	client.Do(http.MethodGet, "/things/lamp", nil)
	client.As("someone", "staff", "auditor").Do(http.MethodGet, "/things/lamp", nil)
	client.Do(http.MethodGet, "/things/lamp", nil)
	want := []string{
		string(apitoken.Person) + " " + apitest.PersonID + " apitest-person@example.com []",
		string(apitoken.Person) + " someone someone@example.com [staff auditor]",
		string(apitoken.Person) + " " + apitest.PersonID + " apitest-person@example.com []",
	}
	if len(seen) != len(want) {
		t.Fatalf("the handler saw %d requests, want %d", len(seen), len(want))
	}
	for i, caller := range seen {
		if got := fmt.Sprintf("%s %s %s %v", caller.Kind, caller.ID, caller.Email, caller.Roles); got != want[i] {
			t.Errorf("request %d came from %s, want %s", i+1, got, want[i])
		}
	}
}
