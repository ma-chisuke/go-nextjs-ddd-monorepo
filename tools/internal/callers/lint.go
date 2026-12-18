package callers

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// Lint checks the list of callers of every API document in fsys: the root of
// the document has x-callers, a list of at least one name; each name is web
// or a context of the repository, and not the context of the document; and
// no name comes twice.
func Lint(fsys fs.FS) ([]finding.Finding, error) {
	docs, err := Documents(fsys)
	if err != nil {
		return nil, err
	}
	contexts, err := Contexts(fsys)
	if err != nil {
		return nil, err
	}
	var findings []finding.Finding
	for _, doc := range docs {
		findings = append(findings, lintDocument(doc, contexts)...)
	}
	return findings, nil
}

// lintDocument checks the list of one document against the contexts of the
// repository.
func lintDocument(doc Document, contexts []string) []finding.Finding {
	if doc.problem != "" {
		fix := "name who may call the API at the root of the document, such as `x-callers: [web]`, as " + guide + " says"
		if doc.problemRule == RuleParse {
			fix = "correct the YAML; `make lint-contracts` names the problem too"
		}
		return []finding.Finding{newFinding(doc.Path, doc.problemLine, doc.problemRule, doc.problem, fix)}
	}
	var findings []finding.Finding
	seen := map[string]bool{}
	for _, c := range doc.Callers {
		switch {
		case seen[c.Name]:
			findings = append(findings, newFinding(doc.Path, c.Line, RuleDuplicate,
				fmt.Sprintf("%s names %s twice", key, c.Name), "name each caller once"))
		case c.Name == doc.Context:
			findings = append(findings, newFinding(doc.Path, c.Line, RuleOwn,
				fmt.Sprintf("%s names %s, the context of this API, which does not call its own API", key, c.Name),
				"take "+c.Name+" out of "+key))
		case c.Name != Web && !slices.Contains(contexts, c.Name):
			findings = append(findings, newFinding(doc.Path, c.Line, RuleUnknown,
				fmt.Sprintf("%s names %q, which is neither web, the server of the frontend, nor a context of this repository, a directory of %s/ (%s)",
					key, c.Name, contextsDir, known(contexts)),
				"name web or a context, or take the name out"))
		}
		seen[c.Name] = true
	}
	return findings
}

// known lists the contexts for a message.
func known(contexts []string) string {
	if len(contexts) == 0 {
		return "there is none"
	}
	return "there are " + strings.Join(contexts, ", ")
}
