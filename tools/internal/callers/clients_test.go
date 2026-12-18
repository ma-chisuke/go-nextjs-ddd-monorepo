package callers

import (
	"slices"
	"strings"
	"testing"
)

func TestClients(t *testing.T) {
	tests := []struct {
		name    string
		changes map[string]string
		want    []string
	}{
		{"the sample", nil, nil},
		{
			"a context with a client that the document does not name",
			map[string]string{facilityDoc: document(list("web"))},
			[]string{facilityClient + ":1: [callers/not-named]"},
		},
		{
			"the frontend with a client that the document does not name",
			map[string]string{facilityDoc: document(list("reservation"))},
			[]string{roomsModule + ":1: [callers/not-named]", facilityOperations + ":1: [callers/not-named]", clientsPath + ":5: [callers/not-named]"},
		},
		{
			"a context named without a client",
			map[string]string{reservationDoc: document(list("web", "notification"))},
			[]string{reservationDoc + ":7: [callers/no-client]"},
		},
		{
			"web named without a client",
			map[string]string{
				clientsPath: "import type { paths } from \"../facility.gen\";\n",
				roomsModule: "",
			},
			[]string{reservationDoc + ":6: [callers/no-client]"},
		},
		{
			// A list that no module uses is not the client of web.
			"web named with a list that no module uses",
			map[string]string{
				clientsPath: "import type { paths } from \"../facility.gen\";\n",
			},
			[]string{reservationDoc + ":6: [callers/no-client]"},
		},
		{
			"a list of the frontend for an API that does not name web",
			map[string]string{
				reservationDoc: document(list("notification")),
				clientsPath:    "import type { paths } from \"../facility.gen\";\n",
			},
			[]string{reservationDoc + ":6: [callers/no-client]", reservationOperations + ":1: [callers/not-named]"},
		},
		{
			"a document without a client",
			map[string]string{"contracts/http/billing.openapi.yaml": document(list("web", "reservation"))},
			[]string{"contracts/http/billing.openapi.yaml:6: [callers/no-client]", "contracts/http/billing.openapi.yaml:7: [callers/no-client]"},
		},
		{
			// lint-contracts reports the list; the clients are not judged
			// against a list that is wrong.
			"a document whose list is wrong",
			map[string]string{facilityDoc: document(list("web", "billing"))},
			nil,
		},
		{
			"a document without a list",
			map[string]string{facilityDoc: document("")},
			nil,
		},
		{
			// gen-check-api reports a client of a context without a
			// document.
			"a client of an API without a document",
			map[string]string{"backend/internal/reservation/internal/adapter/billing/oapi-codegen.yaml": "package: billing\n"},
			nil,
		},
		{
			"a server is no client",
			map[string]string{"backend/internal/notification/internal/adapter/http/oapi-codegen.yaml": "package: http\n"},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings, err := Clients(repository(with(sample(), tt.changes)))
			if err != nil {
				t.Fatal(err)
			}
			if got := places(findings); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Every module of the frontend that imports the types of an API is a client
// of it, at the line of the import, and the frontend is web.
func TestClientsOfTheFrontend(t *testing.T) {
	files := with(sample(), map[string]string{
		facilityDoc: document(list("reservation")),
		"frontend/src/app/rooms/page.tsx": "import { x } from \"@/lib/api/facility.gen.ts\";\n" +
			"const y = await import(\"../../lib/api/facility.gen\");\n",
		"frontend/src/lib/api/server/other.mjs": "export * from \"../facility.gen.js\";\n",
		// Not the generated types: another directory, a package, and a
		// comment.
		"frontend/src/features/facility/x.ts": "import { a } from \"./facility.gen\";\nimport b from \"facility.gen\";\n" +
			"/* import c from \"@/lib/api/facility.gen\"; */\n * import d from \"@/lib/api/facility.gen\";\n",
		"frontend/src/lib/api/server/notes.md": "import { a } from \"../facility.gen\";\n",
		"frontend/node_modules/x/index.ts":     "import { a } from \"../../src/lib/api/facility.gen\";\n",
	})
	findings, err := Clients(repository(files))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"frontend/src/app/rooms/page.tsx:1: [callers/not-named]",
		"frontend/src/app/rooms/page.tsx:2: [callers/not-named]",
		roomsModule + ":1: [callers/not-named]",
		facilityOperations + ":1: [callers/not-named]",
		clientsPath + ":5: [callers/not-named]",
		"frontend/src/lib/api/server/other.mjs:1: [callers/not-named]",
	}
	slices.Sort(want)
	if got := places(findings); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, f := range findings {
		what, fix := "the frontend imports the types of the API of facility", "or remove the import"
		if f.Path == facilityOperations {
			what, fix = "the frontend lists operations of the API of facility", "or remove the list"
		}
		if !strings.Contains(f.Message, what) || !strings.Contains(f.Fix, "add web to x-callers of "+facilityDoc) ||
			!strings.Contains(f.Fix, fix) {
			t.Errorf("got %q", f.String())
		}
	}
}

func TestClientsSayWhatToDo(t *testing.T) {
	files := with(sample(), map[string]string{
		facilityDoc:    document(list("web")),
		reservationDoc: document(list("web", "notification")),
		clientsPath:    "",
	})
	findings, err := Clients(repository(files))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range findings {
		got = append(got, f.String())
	}
	want := []string{
		"backend/internal/reservation/internal/adapter/facility/oapi-codegen.yaml:1: [callers/not-named] reservation has a client of the API of facility, " +
			"and contracts/http/facility.openapi.yaml does not name reservation in x-callers, so the API refuses the tokens of reservation with 401. " +
			"Fix: add reservation to x-callers of contracts/http/facility.openapi.yaml, or remove the client. See TPL-0033.",
		"contracts/http/reservation.openapi.yaml:6: [callers/no-client] x-callers names web, and no module of frontend/src/ imports the types of this API, " +
			"frontend/src/lib/api/reservation.gen.ts. Fix: list the operations that the screens call in frontend/src/lib/api/reservation.operations.yaml, " +
			"and call them through a client of frontend/src/lib/api/server/clients.ts, as docs/guides/add-a-screen.md says, or take web out of x-callers. " +
			"See TPL-0033.",
		"contracts/http/reservation.openapi.yaml:7: [callers/no-client] x-callers names notification, and notification has no client of this API, " +
			"backend/internal/notification/internal/adapter/reservation/oapi-codegen.yaml. Fix: give notification its client, " +
			"as docs/guides/add-a-context.md says, or take notification out of x-callers. See TPL-0033.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The clients of the contexts are the configurations of oapi-codegen in an
// adapter of another context, in the order of their paths: not the server of
// a context's own API, and not the frontend.
func TestContextClients(t *testing.T) {
	billingClient := "backend/internal/notification/internal/adapter/billing/oapi-codegen.yaml"
	files := with(sample(), map[string]string{
		billingClient: "package: billing\n",
		"backend/internal/notification/internal/adapter/http/oapi-codegen.yaml": "package: http\n",
		"backend/internal/notification/internal/adapter/smtp/smtp.go":           "package smtp\n",
	})
	got, err := ContextClients(repository(files))
	if err != nil {
		t.Fatal(err)
	}
	want := []ContextClient{
		{Context: "notification", API: "billing", Path: billingClient},
		{Context: "reservation", API: "facility", Path: facilityClient},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got, err := ContextClients(repository(nil)); err != nil || len(got) != 0 {
		t.Errorf("a repository without a backend has the clients %+v and %v", got, err)
	}
}

func TestClientsOfARepositoryWithoutContexts(t *testing.T) {
	findings, err := Clients(repository(map[string]string{"README.md": "# A project\n"}))
	if err != nil || len(findings) != 0 {
		t.Errorf("got %q and %v", findings, err)
	}
}
