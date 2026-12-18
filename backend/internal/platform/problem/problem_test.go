package problem_test

import (
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem/problemtest"
)

// Every kind of problem that every API can answer with has a page.
func TestEveryCommonProblemHasAPage(t *testing.T) {
	t.Parallel()
	problemtest.AssertDocumented(t, problem.CommonTypes()...)
}
