// Package callers holds who may call the API of each bounded context
// (TPL-0033). The API document of a context,
// contracts/http/<context>.openapi.yaml, names its callers in a list at its
// root, x-callers: web, the server of the frontend, which speaks for people,
// and the other contexts that call the API as their processes. The list is
// the list of issuers whose tokens the API trusts (TPL-0030), and no other
// file writes it by hand.
//
// Lint checks the list of each document: it is there, it holds at least one
// name, each name is web or a context of the repository other than the
// context of the document, and no name comes twice. Clients checks that the
// list agrees with the clients of the API: each context that generates a
// client of the API, and the frontend when a module of it imports the types
// of the API, is named, and each name has such a client. Each client lists
// the operations of the API that its caller calls, and holds those alone
// (lists.go); Clients checks these lists too. Generate writes the list of
// callers where the code of the API reads it, and for web and each context
// the APIs that it may call, where the units of the infrastructure read them
// to let the calls through the security groups (generate.go); Stale reports
// each generated file that differs from what Generate would write. Documents,
// ContextClients, and Lists give the lists of callers, the clients of the
// contexts, and the operations that each caller uses to other checks and
// generators, such as the rule of lint-arch that keeps a synchronous call one
// step deep.
// docs/guides/add-a-context.md describes the rules for the people who meet a
// finding.
package callers

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// Rule identifiers of Lint.
const (
	RuleParse     = "callers/parse"
	RuleRequired  = "callers/required"
	RuleUnknown   = "callers/unknown"
	RuleOwn       = "callers/own"
	RuleDuplicate = "callers/duplicate"
)

// Rule identifiers of Clients.
const (
	RuleNotNamed = "callers/not-named"
	RuleNoClient = "callers/no-client"
)

// Rule identifiers of Stale.
const (
	RuleMissing    = "gen/missing"
	RuleStale      = "gen/stale"
	RuleNoDocument = "gen/no-document"
)

const (
	// see names the decision record that explains the rules.
	see = "TPL-0033"
	// guide describes the rules for the people who meet a finding.
	guide = "docs/guides/add-a-context.md"
	// documentsDir holds the API documents, one for each context with an API.
	documentsDir = "contracts/http"
	// documentSuffix ends the name of an API document.
	documentSuffix = ".openapi.yaml"
	// key is the member of the root of an API document that names the
	// callers.
	key = "x-callers"
	// Web is the caller that the server of the frontend is: the issuer of the
	// tokens of people (TPL-0030).
	Web = "web"
	// contextsDir holds the code of each context, and of platform.
	contextsDir = "backend/internal"
	// platformName is the directory of contextsDir that is no context.
	platformName = "platform"
)

// documentName is the name of an API document: the name of its context.
var documentName = regexp.MustCompile(`^([a-z][a-z0-9-]*)` + regexp.QuoteMeta(documentSuffix) + `$`)

// Document is the API document of a context, as far as this package reads
// it.
type Document struct {
	// Path is the path of the document from the root of the repository.
	Path string
	// Context is the context whose API the document describes: the name of
	// the file.
	Context string
	// Line is the line of x-callers, or 1 when the document has none.
	Line int
	// Callers are the entries of x-callers, in the order of the document.
	Callers []Caller
	// Operations are the operationIds of the operations of the document, in
	// the order of the document: what a list of a caller names (Lists).
	Operations []string
	// problem says why the document names no list of callers, and is empty
	// when it names one. problemLine is its line.
	problem     string
	problemRule string
	problemLine int
}

// parsed tells whether the document is YAML that this package could read.
func (d Document) parsed() bool {
	return d.problemRule != RuleParse
}

// Caller is an entry of x-callers.
type Caller struct {
	// Name is the name of the caller: web, or the name of a context.
	Name string
	// Line is the line of the entry.
	Line int
}

// Names returns the names of the callers, sorted, each once.
func (d Document) Names() []string {
	names := make([]string, 0, len(d.Callers))
	for _, c := range d.Callers {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// errorLine finds the line in an error of the YAML parser.
var errorLine = regexp.MustCompile(`line (\d+)`)

// Documents reads every API document of the repository, in the order of
// their paths. A document that does not parse, or whose x-callers is missing
// or no list of names, is there with what is wrong; Lint reports it.
func Documents(fsys fs.FS) ([]Document, error) {
	entries, err := fs.ReadDir(fsys, documentsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var docs []Document
	for _, entry := range entries {
		m := documentName.FindStringSubmatch(entry.Name())
		if entry.IsDir() || m == nil {
			continue
		}
		p := documentsDir + "/" + entry.Name()
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		docs = append(docs, parse(p, m[1], data))
	}
	return docs, nil
}

// parse reads the list of callers of the document at p.
func parse(p, context string, data []byte) Document {
	doc := Document{Path: p, Context: context, Line: 1}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		doc.problem, doc.problemRule, doc.problemLine = "the document does not parse: "+oneLine(err.Error()), RuleParse, 1
		if m := errorLine.FindStringSubmatch(err.Error()); m != nil {
			doc.problemLine, _ = strconv.Atoi(m[1])
		}
		return doc
	}
	top := &root
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		top = root.Content[0]
	}
	doc.Operations = operationIDs(top)
	list, line := member(top, key)
	if list == nil {
		doc.problem, doc.problemRule, doc.problemLine = "the document names no callers: its root has no list "+key, RuleRequired, 1
		return doc
	}
	doc.Line = line
	if list.Kind != yaml.SequenceNode || len(list.Content) == 0 {
		doc.problem, doc.problemRule, doc.problemLine = key+" is not a list of at least one name", RuleRequired, line
		return doc
	}
	for i, entry := range list.Content {
		if entry.Kind != yaml.ScalarNode || entry.Tag != "!!str" {
			doc.problem, doc.problemRule, doc.problemLine = fmt.Sprintf("entry %d of %s is not a name", i+1, key), RuleRequired, entry.Line
			return doc
		}
		doc.Callers = append(doc.Callers, Caller{Name: entry.Value, Line: entry.Line})
	}
	return doc
}

// methods are the keys of a path item of OpenAPI that hold an operation.
var methods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// operationIDs returns the operationId of each operation under paths of the
// root of a document, in the order of the document. An operation without an
// operationId has none to list; lint-contracts fails on it.
func operationIDs(top *yaml.Node) []string {
	paths, _ := member(top, "paths")
	if paths == nil || paths.Kind != yaml.MappingNode {
		return nil
	}
	var ids []string
	for i := 1; i < len(paths.Content); i += 2 {
		item := paths.Content[i]
		if item.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(item.Content); j += 2 {
			if !slices.Contains(methods, item.Content[j].Value) {
				continue
			}
			if id, _ := member(item.Content[j+1], "operationId"); id != nil && id.Kind == yaml.ScalarNode {
				ids = append(ids, id.Value)
			}
		}
	}
	return ids
}

// member returns the value of the key of a mapping, and the line of the key.
func member(n *yaml.Node, name string) (*yaml.Node, int) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, 0
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return n.Content[i+1], n.Content[i].Line
		}
	}
	return nil, 0
}

// Contexts returns the contexts of the repository: the directories under
// backend/internal/ other than platform, in order. Go ignores directories
// whose names start with "." or "_", and testdata; so does this list.
func Contexts(fsys fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(fsys, contextsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var contexts []string
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || name == platformName || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
			name == "testdata" || name == "vendor" {
			continue
		}
		contexts = append(contexts, name)
	}
	slices.Sort(contexts)
	return contexts, nil
}

// newFinding returns a finding of the rules of this package.
func newFinding(p string, line int, rule, message, fix string) finding.Finding {
	return finding.Finding{Path: p, Line: line, Rule: rule, Message: message, Fix: fix, See: see}
}

// oneLine joins the lines of a message, so that a finding stays on one line.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
