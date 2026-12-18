package domain_test

import (
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// A rule of the domain that says no is a refusal, whatever its kind: the
// line of the use case says refused (TPL-0035).
func TestEachRuleIsARefusal(t *testing.T) {
	t.Parallel()
	for _, kind := range domain.Kinds() {
		if !(&domain.Error{Kind: kind}).Refused() {
			t.Errorf("the rule %d is no refusal", kind)
		}
	}
}
