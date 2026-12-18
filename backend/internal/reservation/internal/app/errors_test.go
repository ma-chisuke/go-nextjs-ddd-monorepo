package app_test

import (
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
)

// Each kind of business error of a use case is a refusal, a problem of the
// caller's making, or a failure of the system, and the line of the use case
// says which (TPL-0035). A kind that no table knows is no refusal.
func TestEachKindIsARefusalOrAFailure(t *testing.T) {
	t.Parallel()
	failures := map[app.Kind]bool{app.KindFacilityUnavailable: true, app.KindTooManyConflicts: true}
	for _, kind := range app.Kinds() {
		if got := (&app.Error{Kind: kind}).Refused(); got == failures[kind] {
			t.Errorf("the kind %d: Refused = %v, want %v", kind, got, !failures[kind])
		}
	}
	if (&app.Error{}).Refused() {
		t.Error("an error without a kind is a refusal")
	}
}
