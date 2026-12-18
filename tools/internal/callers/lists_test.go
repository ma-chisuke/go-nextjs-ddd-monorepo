package callers

import (
	"slices"
	"strings"
	"testing"
)

func TestDocumentsReadTheOperations(t *testing.T) {
	tests := []struct {
		name  string
		paths string
		want  []string
	}{
		{"the operations in the order of the document", operationsYAML, []string{"listRooms", "registerRoom", "getRoom"}},
		{"no paths", "", nil},
		{"no operations", "paths: {}\n", nil},
		{"paths that are no mapping", "paths: [/rooms]\n", nil},
		{"a path that is no mapping", "paths:\n  /rooms: null\n  /rooms/{roomId}:\n    get:\n      operationId: getRoom\n", []string{"getRoom"}},
		{"an operationId that is no name", "paths:\n  /rooms:\n    get:\n      operationId: [listRooms]\n", nil},
		{"every method", "paths:\n  /a:\n" + methodsYAML(), slices.Clone(methods)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := "openapi: 3.1.0\nx-callers: [web]\n" + tt.paths
			docs, err := Documents(repository(map[string]string{facilityDoc: doc}))
			if err != nil {
				t.Fatal(err)
			}
			if len(docs) != 1 || !slices.Equal(docs[0].Operations, tt.want) {
				t.Errorf("got %+v, want the operations %q", docs, tt.want)
			}
		})
	}
	// A document whose list of callers is wrong still has its operations.
	docs, err := Documents(repository(map[string]string{facilityDoc: document("")}))
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 1 || len(docs[0].Operations) != 3 || !docs[0].parsed() {
		t.Errorf("a document without x-callers: got %+v", docs)
	}
	docs, err = Documents(repository(map[string]string{facilityDoc: "openapi: [\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 1 || docs[0].parsed() {
		t.Errorf("a document that does not parse: got %+v", docs)
	}
}

// methodsYAML gives each method of a path item an operation whose
// operationId is the name of the method.
func methodsYAML() string {
	var b strings.Builder
	for _, m := range methods {
		b.WriteString("    " + m + ":\n      operationId: " + m + "\n")
	}
	return b.String()
}

func TestListsReadTheListOfEachClient(t *testing.T) {
	files := with(sample(), map[string]string{
		// Not a list: no context in upper case, another suffix, another
		// directory, and the server of an API.
		"frontend/src/lib/api/Billing.operations.yaml":     operationList(true, "x"),
		"frontend/src/lib/api/billing.operations.yml":      operationList(true, "x"),
		"frontend/src/lib/api/old/billing.operations.yaml": operationList(true, "x"),
		facilityServer: "package: http\noutput: api.gen.go\n" + operationList(false, "x"),
	})
	got, err := Lists(repository(files))
	if err != nil {
		t.Fatal(err)
	}
	want := []List{
		{Caller: "reservation", API: "facility", Path: facilityClient, Line: 6, Operations: []Operation{{"getRoom", 7}}},
		{
			Caller: Web, API: "facility", Path: facilityOperations, Line: 1,
			Operations: []Operation{{"registerRoom", 2}, {"listRooms", 3}, {"getRoom", 4}},
		},
		{Caller: Web, API: "reservation", Path: reservationOperations, Line: 1, Operations: []Operation{{"listRooms", 2}}},
	}
	if !slices.EqualFunc(got, want, func(a, b List) bool {
		return a.Caller == b.Caller && a.API == b.API && a.Path == b.Path && a.Line == b.Line &&
			slices.Equal(a.Operations, b.Operations) && a.problem == ""
	}) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got, err := Lists(repository(nil)); err != nil || len(got) != 0 {
		t.Errorf("a repository without clients has the lists %+v and %v", got, err)
	}
}

func TestIDsNameEachOperationOnce(t *testing.T) {
	l := List{Operations: []Operation{{"getRoom", 2}, {"listRooms", 3}, {"getRoom", 4}}}
	if got := l.IDs(); !slices.Equal(got, []string{"getRoom", "listRooms"}) {
		t.Errorf("got %q", got)
	}
	if got := (List{}).IDs(); len(got) != 0 {
		t.Errorf("an empty list: got %q", got)
	}
}

// The rules of the lists, which Clients checks.
func TestClientsCheckTheLists(t *testing.T) {
	tests := []struct {
		name    string
		changes map[string]string
		want    []string
	}{
		{"the sample", nil, nil},
		{
			"a client of a context without a list",
			map[string]string{facilityClient: clientSettings},
			[]string{facilityClient + ":1: [callers/no-list]"},
		},
		{
			"a client with output-options and no list",
			map[string]string{facilityClient: clientSettings + "output-options:\n  skip-prune: false\n"},
			[]string{facilityClient + ":5: [callers/no-list]"},
		},
		{
			"an empty list of a context",
			map[string]string{facilityClient: clientSettings + "output-options:\n  include-operation-ids: []\n"},
			[]string{facilityClient + ":6: [callers/no-list]"},
		},
		{
			"a name, not a list",
			map[string]string{facilityClient: clientSettings + "output-options:\n  include-operation-ids: getRoom\n"},
			[]string{facilityClient + ":6: [callers/no-list]"},
		},
		{
			"an entry that is no name",
			map[string]string{facilityClient: clientSettings + operationList(false, "getRoom", "[listRooms]")},
			[]string{facilityClient + ":8: [callers/no-list]"},
		},
		{
			"a number",
			map[string]string{facilityClient: clientSettings + operationList(false, "7")},
			[]string{facilityClient + ":7: [callers/no-list]"},
		},
		{
			"an operation that the document does not have",
			map[string]string{facilityClient: clientSettings + operationList(false, "getRoom", "getRooms", "GetRoom")},
			[]string{facilityClient + ":8: [callers/unknown-operation]", facilityClient + ":9: [callers/unknown-operation]"},
		},
		{
			"an operation twice",
			map[string]string{facilityClient: clientSettings + operationList(false, "getRoom", "listRooms", "getRoom")},
			[]string{facilityClient + ":9: [callers/duplicate]"},
		},
		{
			"a configuration that does not parse",
			map[string]string{facilityClient: clientSettings + "output-options: [\n"},
			[]string{facilityClient + ":6: [callers/parse]"},
		},
		{
			"a list of the frontend without its key",
			map[string]string{facilityOperations: "operations:\n  - getRoom\n"},
			[]string{facilityOperations + ":1: [callers/no-list]"},
		},
		{
			"an operation of the frontend that the document does not have",
			map[string]string{reservationOperations: operationList(true, "listRooms", "bookRoom")},
			[]string{reservationOperations + ":3: [callers/unknown-operation]"},
		},
		{
			"an empty list of the frontend",
			map[string]string{reservationOperations: "\n"},
			[]string{reservationOperations + ":1: [callers/no-list]"},
		},
		{
			"types that the frontend imports without a list",
			map[string]string{facilityOperations: ""},
			[]string{roomsModule + ":1: [callers/no-list]", clientsPath + ":5: [callers/no-list]"},
		},
		{
			// The check of the generated code reports a list or a client of
			// an API without a document.
			"lists of an API without a document",
			map[string]string{
				"frontend/src/lib/api/billing.operations.yaml":                            operationList(true, "x"),
				"backend/internal/reservation/internal/adapter/billing/oapi-codegen.yaml": clientSettings,
			},
			nil,
		},
		{
			// lint-contracts reports a document that does not parse.
			"lists of an API whose document does not parse",
			map[string]string{
				facilityDoc:    "openapi: [\n",
				facilityClient: clientSettings + operationList(false, "getRooms"),
			},
			nil,
		},
		{
			"a list of an API whose list of callers is wrong",
			map[string]string{
				facilityDoc:    document(list("web", "billing")),
				facilityClient: clientSettings + operationList(false, "getRooms"),
			},
			[]string{facilityClient + ":7: [callers/unknown-operation]"},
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

func TestListsSayWhatToDo(t *testing.T) {
	files := with(sample(), map[string]string{
		facilityClient:        clientSettings,
		reservationOperations: "",
		reservationDoc:        "openapi: 3.1.0\nx-callers: [web]\npaths: {}\n",
		clientsPath:           "import type { paths } from \"../reservation.gen\";\n",
		facilityOperations:    operationList(true, "registerRoom", "getRooms"),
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
		"backend/internal/reservation/internal/adapter/facility/oapi-codegen.yaml:1: [callers/no-list] reservation has a client of the API of facility, " +
			"and its configuration lists no operations in output-options.include-operation-ids, so the client holds every operation of the API, " +
			"and a change to any of them changes reservation. Fix: list the operationIds that reservation calls in output-options.include-operation-ids, " +
			"as docs/guides/add-a-context.md says. See TPL-0033.",
		"frontend/src/lib/api/facility.operations.yaml:3: [callers/unknown-operation] include-operation-ids lists \"getRooms\", and no operation of " +
			"contracts/http/facility.openapi.yaml has that operationId (it has listRooms, registerRoom, getRoom), so the client cannot call it. " +
			"Fix: write the operationId as contracts/http/facility.openapi.yaml has it, or take getRooms out of the list. See TPL-0033.",
		"frontend/src/lib/api/server/clients.ts:1: [callers/no-list] the frontend imports the types of the API of reservation, and does not list " +
			"the operations of the API that it calls in frontend/src/lib/api/reservation.operations.yaml, so make gen writes no types of the API. " +
			"Fix: list the operationIds that the screens call in include-operation-ids of frontend/src/lib/api/reservation.operations.yaml, " +
			"as docs/guides/add-a-screen.md says. See TPL-0033.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	files = with(sample(), map[string]string{
		reservationDoc:        "openapi: 3.1.0\nx-callers: [web]\npaths: {}\n",
		reservationOperations: "# A list without its key.\n",
	})
	findings, err = Clients(repository(files))
	if err != nil {
		t.Fatal(err)
	}
	got = got[:0]
	for _, f := range findings {
		got = append(got, f.String())
	}
	want = []string{
		"frontend/src/lib/api/reservation.operations.yaml:1: [callers/no-list] the list has no include-operation-ids, so the types of the API " +
			"of reservation that make gen writes for the frontend hold no operation. Fix: list the operationIds that the screens call in " +
			"include-operation-ids, as docs/guides/add-a-screen.md says. See TPL-0033.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	files = with(sample(), map[string]string{
		reservationDoc:        "openapi: 3.1.0\nx-callers: [web]\npaths: {}\n",
		reservationOperations: operationList(true, "listRooms"),
	})
	findings, err = Clients(repository(files))
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || !strings.Contains(findings[0].Message, "(it has none)") {
		t.Errorf("a document without operations: got %q", findings)
	}

	findings, err = Clients(repository(with(sample(), map[string]string{facilityClient: clientSettings + "output-options: [\n"})))
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || !strings.HasPrefix(findings[0].Message, "the file does not parse: ") || findings[0].Fix != "correct the YAML" {
		t.Errorf("a configuration that does not parse: got %q", findings)
	}
}
