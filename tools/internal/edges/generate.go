package edges

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// Rule identifiers of Stale, those of the other generators.
const (
	RuleMissing = "gen/missing"
	RuleStale   = "gen/stale"
)

// see names the decision record that asks for the map.
const see = "TPL-0033"

// Generate writes the map of the repository in root to File.
func Generate(root *os.Root) error {
	m, err := Read(root.FS())
	if err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(File), 0o755); err != nil {
		return err
	}
	return root.WriteFile(File, m.Markdown(), 0o644)
}

// Stale compares the map in fsys with what Generate would write now. A map
// that differs is a finding at the first line that differs.
func Stale(fsys fs.FS) ([]finding.Finding, error) {
	m, err := Read(fsys)
	if err != nil {
		return nil, err
	}
	want := m.Markdown()
	got, err := fs.ReadFile(fsys, File)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return []finding.Finding{{
			Path: File, Line: 1, Rule: RuleMissing,
			Message: "the map of the edges between the contexts does not exist",
			Fix:     "run make gen", See: see,
		}}, nil
	case err != nil:
		return nil, err
	case bytes.Equal(got, want):
		return nil, nil
	}
	return []finding.Finding{{
		Path: File, Line: firstDifference(got, want), Rule: RuleStale,
		Message: "the map is not what make gen writes from the lists of the operations of the clients of the APIs " +
			"and from the AsyncAPI documents",
		Fix: "run make gen; to change an edge, change its list or its AsyncAPI document, and run make gen", See: see,
	}}, nil
}

// firstDifference returns the first line of got that differs from want,
// counted from 1, or the last line of got when got lacks lines at its end.
func firstDifference(got, want []byte) int {
	gotLines, wantLines := bytes.SplitAfter(got, []byte("\n")), bytes.SplitAfter(want, []byte("\n"))
	line := 1
	for line <= len(gotLines) && line <= len(wantLines) && bytes.Equal(gotLines[line-1], wantLines[line-1]) {
		line++
	}
	last := bytes.Count(got, []byte("\n"))
	if !bytes.HasSuffix(got, []byte("\n")) {
		last++
	}
	return max(1, min(line, last))
}
