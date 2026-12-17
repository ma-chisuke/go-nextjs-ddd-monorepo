package events

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

const (
	// personalDataKeyword marks a property of an event schema that holds
	// personal data, with the value true (TPL-0031). JSON Schema reads a
	// keyword that it does not know as an annotation.
	personalDataKeyword = "x-personal-data"
	// retentionKey is the key at the top of the AsyncAPI document of a
	// consumer that says for how many days the context keeps the personal
	// data of the events that it receives.
	retentionKey = "x-personal-data-retention-days"
)

// retentions sets RetentionDays of each subscription, from the document of
// its context. A context that receives an event with personal data and does
// not say how long it keeps the data is a finding, and so is a value that is
// no number of days.
func retentions(lib *library, subs []Subscription) ([]finding.Finding, error) {
	var findings []finding.Finding
	add := func(p string, line int, message string) {
		f := newFinding(p, line, RuleRetention, message,
			fmt.Sprintf("decide for how many days the context keeps that data, in its queues and in its tables, "+
				"and write the number at the top of the document, such as %s: 14", retentionKey))
		f.See = seePersonal
		findings = append(findings, f)
	}
	for i := range subs {
		sub := &subs[i]
		doc, err := lib.load(sub.Document)
		if err != nil {
			return nil, err
		}
		if declared := member(doc.top, retentionKey); declared != nil {
			days, err := strconv.Atoi(scalar(declared))
			if err != nil || days < 1 || declared.ShortTag() != "!!int" {
				add(doc.path, declared.Line, retentionKey+" is not a number of days, a whole number from 1 up")
				continue
			}
			sub.RetentionDays = days
			continue
		}
		for _, eventType := range sub.Types {
			held, err := personalData(lib.fsys, eventType)
			if err != nil {
				return nil, err
			}
			if held != "" {
				add(doc.path, 1, fmt.Sprintf("the context receives %s, which holds personal data at %s, and the document does not say how long the context keeps it",
					eventType, held))
				break
			}
		}
	}
	return findings, nil
}

// personalData returns the place of the first schema that is marked as
// personal data in the schema of an event, and "" when nothing is marked. It
// follows the references to files next to the schema. A schema that does not
// exist or does not parse marks nothing: Lint reports it.
func personalData(fsys fs.FS, eventType string) (string, error) {
	m := typeName.FindStringSubmatch(eventType)
	if m == nil {
		return "", nil
	}
	files := []string{path.Join(contractsDir, m[1], m[2]+".v"+m[3]+".json")}
	for i := 0; i < len(files); i++ {
		p := files[i]
		data, err := fs.ReadFile(fsys, p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		doc, err := parseJSON(data)
		if err != nil {
			continue
		}
		held := ""
		walkSchemas("", doc.value, func(ptr string, s map[string]any) {
			if marked, _ := s[personalDataKeyword].(bool); marked && held == "" {
				held = pointer(ptr) + " of " + p
			}
			ref, _ := s["$ref"].(string)
			if file, ok := refFile(path.Dir(p), ref); ok && !slices.Contains(files, file) {
				files = append(files, file)
			}
		})
		if held != "" {
			return held, nil
		}
	}
	return "", nil
}
