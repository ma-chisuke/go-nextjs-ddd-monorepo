package app

import "testing"

// Each kind of business error is a refusal, a problem of the caller's
// making, or a failure of the system, and the line of the use case says which
// (TPL-0035). A kind that no table knows is no refusal.
func TestEachKindIsARefusalOrAFailure(t *testing.T) {
	t.Parallel()
	failures := map[Kind]bool{KindTooManyConflicts: true}
	for _, kind := range Kinds() {
		if got := (&Error{Kind: kind}).Refused(); got == failures[kind] {
			t.Errorf("the kind %d: Refused = %v, want %v", kind, got, !failures[kind])
		}
	}
	if (&Error{}).Refused() {
		t.Error("an error without a kind is a refusal")
	}
}
