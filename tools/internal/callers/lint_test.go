package callers

import (
	"slices"
	"strings"
	"testing"
)

func TestDocumentsReadTheListOfEachAPI(t *testing.T) {
	files := with(sample(), map[string]string{
		// Not an API document: another suffix, and a directory.
		"contracts/http/facility.openapi.json":     "{}",
		"contracts/http/old/facility.openapi.yaml": document(""),
	})
	docs, err := Documents(repository(files))
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 2 {
		t.Fatalf("got %d documents, want facility and reservation: %+v", len(docs), docs)
	}
	facility := docs[0]
	if facility.Path != facilityDoc || facility.Context != "facility" || facility.Line != 5 {
		t.Errorf("got %+v, want the document of facility with x-callers on line 5", facility)
	}
	if want := []Caller{{"web", 6}, {"reservation", 7}}; !slices.Equal(facility.Callers, want) {
		t.Errorf("got the callers %+v, want %+v", facility.Callers, want)
	}
	if got := facility.Names(); !slices.Equal(got, []string{"reservation", "web"}) {
		t.Errorf("got the names %q, want them sorted", got)
	}
	if docs, err := Documents(repository(nil)); err != nil || len(docs) != 0 {
		t.Errorf("a repository without contracts/http has %d documents and %v", len(docs), err)
	}
}

func TestContextsAreTheDirectoriesOfTheBackend(t *testing.T) {
	files := with(sample(), map[string]string{
		"backend/internal/_old/a.go":     "package old\n",
		"backend/internal/.hidden/a.go":  "package hidden\n",
		"backend/internal/testdata/a.go": "package testdata\n",
		"backend/internal/vendor/a.go":   "package vendor\n",
		"backend/internal/README.md":     "# Contexts\n",
	})
	got, err := Contexts(repository(files))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"facility", "notification", "reservation"}; !slices.Equal(got, want) {
		t.Errorf("got the contexts %q, want %q", got, want)
	}
	if got, err := Contexts(repository(nil)); err != nil || len(got) != 0 {
		t.Errorf("a repository without a backend has the contexts %q and %v", got, err)
	}
}

func TestLint(t *testing.T) {
	tests := []struct {
		name string
		list string
		want []string
	}{
		{"web and a context", list("web", "reservation"), nil},
		{"a context without an API", list("notification"), nil},
		{"no list", "", []string{facilityDoc + ":1: [callers/required]"}},
		{"an empty list", " []", []string{facilityDoc + ":5: [callers/required]"}},
		{"a name, not a list", " web", []string{facilityDoc + ":5: [callers/required]"}},
		{"a mapping", "\n  web: people", []string{facilityDoc + ":5: [callers/required]"}},
		{"an entry that is no name", list("web", "[reservation]"), []string{facilityDoc + ":7: [callers/required]"}},
		{"a number", list("web", "7"), []string{facilityDoc + ":7: [callers/required]"}},
		{"a name that is no context", list("web", "billing"), []string{facilityDoc + ":7: [callers/unknown]"}},
		{"platform", list("platform"), []string{facilityDoc + ":6: [callers/unknown]"}},
		{"a name in upper case", list("Web"), []string{facilityDoc + ":6: [callers/unknown]"}},
		{"its own context", list("web", "facility"), []string{facilityDoc + ":7: [callers/own]"}},
		{"a name twice", list("web", "reservation", "web"), []string{facilityDoc + ":8: [callers/duplicate]"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings, err := Lint(repository(with(sample(), map[string]string{facilityDoc: document(tt.list)})))
			if err != nil {
				t.Fatal(err)
			}
			if got := places(findings); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// The message of an unknown name lists the contexts, so that a name that is
// almost one shows.
func TestLintNamesTheContexts(t *testing.T) {
	findings, err := Lint(repository(with(sample(), map[string]string{facilityDoc: document(list("reservations"))})))
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || !strings.Contains(findings[0].String(), `"reservations"`) ||
		!strings.Contains(findings[0].String(), "there are facility, notification, reservation") ||
		!strings.Contains(findings[0].String(), "See TPL-0033.") {
		t.Errorf("got %q", findings)
	}
	findings, err = Lint(repository(map[string]string{facilityDoc: document(list("reservation"))}))
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || !strings.Contains(findings[0].Message, "there is none") {
		t.Errorf("without a backend, got %q", findings)
	}
}

func TestLintPointsABrokenDocumentAtLint(t *testing.T) {
	findings, err := Lint(repository(map[string]string{facilityDoc: "openapi: [\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := places(findings); len(got) != 1 || !strings.HasPrefix(got[0], facilityDoc+":") || !strings.HasSuffix(got[0], "[callers/parse]") ||
		!strings.Contains(findings[0].Fix, "make lint-contracts") {
		t.Errorf("got %q", findings)
	}
}
