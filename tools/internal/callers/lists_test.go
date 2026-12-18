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
	if len(docs) != 1 || len(docs[0].Operations) != 3 {
		t.Errorf("a document without x-callers: got %+v", docs)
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
