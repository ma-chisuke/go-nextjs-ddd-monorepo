package arch

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/callers"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// checkOneStep applies the rule one-step: a context that another context
// calls does not call a context itself, so that a request waits for one
// other context at most (TPL-0033). A context calls another when it generates
// a client of the other's API, and another context calls it when the API
// document of the context names that context in x-callers; package callers
// reads both. The web server is no context in this rule, so a name web
// counts for nothing. Neither does a name that is no context of the
// repository, or the context of the document itself: lint-contracts reports
// those.
func (c *checker) checkOneStep() error {
	docs, err := callers.Documents(c.fsys)
	if err != nil {
		return err
	}
	clients, err := callers.ContextClients(c.fsys)
	if err != nil {
		return err
	}
	type calledBy struct {
		document string
		contexts []string
	}
	called := map[string]calledBy{}
	for _, doc := range docs {
		var contexts []string
		for _, name := range doc.Names() {
			if name != callers.Web && name != doc.Context && slices.Contains(c.contexts, name) {
				contexts = append(contexts, name)
			}
		}
		if len(contexts) > 0 {
			called[doc.Context] = calledBy{document: doc.Path, contexts: contexts}
		}
	}
	for _, client := range clients {
		by, ok := called[client.Context]
		if !ok {
			continue
		}
		c.add(finding.Finding{
			Path: client.Path, Line: 1, Rule: RuleOneStep, See: seeCallers,
			Message: fmt.Sprintf("%s calls the API of %s through this client, and %s names %s among the callers of %s, "+
				"so a call from %s waits for this call in turn: two steps deep",
				client.Context, client.API, by.document, names(by.contexts, "and"), client.Context, names(by.contexts, "or")),
			Fix: fmt.Sprintf("a context that another context calls does not call a context itself; the web server is no "+
				"context in this rule. Keep in %s a copy of what it needs from %s, which the events of %s feed, and remove "+
				"this client; or let %s keep a copy of what it needs from %s instead of calling it, and take it out of "+
				"x-callers. A design that needs the second step records a decision of the project first (skill write-adr), "+
				"which replaces this rule",
				client.Context, client.API, client.API, names(by.contexts, "and"), client.Context),
		})
	}
	return nil
}

// names joins names for a message: "a", "a and b", "a, b, and c".
func names(list []string, conjunction string) string {
	switch len(list) {
	case 1:
		return list[0]
	case 2:
		return list[0] + " " + conjunction + " " + list[1]
	}
	return strings.Join(list[:len(list)-1], ", ") + ", " + conjunction + " " + list[len(list)-1]
}
