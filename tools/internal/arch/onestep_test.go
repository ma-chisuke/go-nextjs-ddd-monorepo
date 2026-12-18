package arch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckOneStep(t *testing.T) {
	const (
		// A second client of booking, of the API of a context that has no
		// document.
		billingClient = "backend/internal/booking/internal/adapter/billing/oapi-codegen.yaml"
		// A client of catalog, of the API of booking.
		bookingClient = "backend/internal/catalog/internal/adapter/booking/oapi-codegen.yaml"
	)
	at := func(file string) string { return file + ":1: [arch/one-step]" }
	runCases(t, []testCase{
		{
			name:   "one-step fires on the client of a context whose document names a context",
			change: put(bookingAPI, apiDocument("web", "catalog")),
			want:   []string{at(catalogClient)},
		},
		{
			name:   "one-step fires on a context that names no web",
			change: put(bookingAPI, apiDocument("catalog")),
			want:   []string{at(catalogClient)},
		},
		{
			name: "one-step fires on each client of the context",
			change: all(
				put(bookingAPI, apiDocument("web", "catalog")),
				put(billingClient, "package: billing\n"),
			),
			want: []string{at(billingClient), at(catalogClient)},
		},
		{
			name:   "one-step fires on a context that the context it calls calls back",
			change: put(bookingClient, "package: booking\n"),
			want:   []string{at(bookingClient)},
		},
		{
			// lint-contracts reports these names.
			name:   "one-step passes web, a name that is no context, and the context itself",
			change: put(bookingAPI, apiDocument("web", "billing", "booking")),
		},
		{
			name: "one-step passes a context without a document, and one without a client",
			change: all(
				remove(bookingAPI),
				put(catalogHTTP+"/oapi-codegen.yaml", "package: http\noutput: api.gen.go\n"),
			),
		},
		{
			name:   "one-step passes a repository without API documents",
			change: all(remove(bookingAPI), remove(catalogAPI)),
		},
	})
}

// A directory of API documents that cannot be read is an error, not a pass.
func TestCheckOneStepWithoutReadableDocuments(t *testing.T) {
	dir := newRepo(t)
	if err := os.RemoveAll(filepath.Join(dir, "contracts", "http")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "contracts/http", "not a directory\n")
	if findings, err := Check(t.Context(), dir); err == nil {
		t.Errorf("Check() = %v, nil; want the error of reading contracts/http", findings)
	}
}

func TestNames(t *testing.T) {
	tests := []struct {
		list []string
		want string
	}{
		{[]string{"a"}, "a"},
		{[]string{"a", "b"}, "a or b"},
		{[]string{"a", "b", "c"}, "a, b, or c"},
	}
	for _, tt := range tests {
		if got := names(tt.list, "or"); got != tt.want {
			t.Errorf("names(%q) = %q, want %q", tt.list, got, tt.want)
		}
	}
}
