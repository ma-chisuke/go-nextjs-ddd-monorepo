package callers

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// A caller lists the operations of an API that it calls, by operationId, and
// its client holds those alone, so that a change to another operation
// changes nothing of the caller (TPL-0033):
//
//   - a context lists them in the configuration of oapi-codegen of its
//     client, under output-options, in include-operation-ids, the option
//     with which oapi-codegen keeps the named operations and the types that
//     they use;
//   - the frontend lists them for each API that it calls in
//     frontend/src/lib/api/<context>.operations.yaml, in
//     include-operation-ids, next to the types that
//     tools/scripts/gen-frontend.sh writes from the API document cut down to
//     them, frontend/src/lib/api/<context>.gen.ts.
//
// The lists say who uses which operation.

const (
	// includeKey holds a list: the option of oapi-codegen, and the same key
	// in a list of the frontend.
	includeKey = "include-operation-ids"
	// outputOptions holds includeKey in the configuration of oapi-codegen.
	outputOptions = "output-options"
	// listSuffix ends the name of a list of the frontend.
	listSuffix = ".operations.yaml"
	// frontendList is the list of the operations of the API of a context
	// that the frontend calls.
	frontendList = frontendDir + "/lib/api/%s" + listSuffix
)

// Rule identifiers of the lists, which Clients checks.
const (
	RuleNoList           = "callers/no-list"
	RuleUnknownOperation = "callers/unknown-operation"
)

// listName is the name of a list of the frontend: the name of the context
// whose API it lists.
var listName = regexp.MustCompile(`^([a-z][a-z0-9-]*)` + regexp.QuoteMeta(listSuffix) + `$`)

// List is the list of the operations of an API that one caller uses.
type List struct {
	// Caller is the caller: a context, or web.
	Caller string
	// API is the context whose API the caller calls.
	API string
	// Path is the file that holds the list, from the root of the
	// repository: the configuration of oapi-codegen of the client of a
	// context, or a list of the frontend.
	Path string
	// Line is the line of include-operation-ids, or 1 when the file has
	// none.
	Line int
	// Operations are the entries of the list, in the order of the file.
	Operations []Operation
	// problem says why the file holds no list that can be read, with the
	// rule, the line, and what to do; it is empty when the list can be read.
	problem     string
	problemRule string
	problemLine int
	problemFix  string
}

// Operation is an entry of a list: the operationId of an operation of the
// API, and the line of the entry.
type Operation struct {
	ID   string
	Line int
}

// IDs returns the operationIds of the list, each once, in the order of the
// list.
func (l List) IDs() []string {
	ids := make([]string, 0, len(l.Operations))
	for _, op := range l.Operations {
		if !slices.Contains(ids, op.ID) {
			ids = append(ids, op.ID)
		}
	}
	return ids
}

// Lists reads the list of each client of an API in fsys, in the order of
// their paths: the client of each context, as ContextClients finds them, and
// each list of the frontend. A file that does not parse, or that holds no
// list, is there with no operations and with what is wrong; Clients reports
// it.
func Lists(fsys fs.FS) ([]List, error) {
	clients, err := backendClients(fsys)
	if err != nil {
		return nil, err
	}
	lists := make([]List, 0, len(clients))
	for _, c := range clients {
		data, err := fs.ReadFile(fsys, c.path)
		if err != nil {
			return nil, err
		}
		lists = append(lists, readList(List{Caller: c.caller, API: c.api, Path: c.path}, data))
	}
	files, err := fs.Glob(fsys, fmt.Sprintf(frontendList, "*"))
	if err != nil {
		return nil, err
	}
	for _, p := range files {
		m := listName.FindStringSubmatch(path.Base(p))
		if m == nil {
			continue
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		lists = append(lists, readList(List{Caller: Web, API: m[1], Path: p}, data))
	}
	slices.SortFunc(lists, func(a, b List) int { return strings.Compare(a.Path, b.Path) })
	return lists, nil
}

// readList reads the entries of the list in data, the file of l.
func readList(l List, data []byte) List {
	keys, fix := []string{outputOptions, includeKey},
		fmt.Sprintf("list the operationIds that %s calls in %s.%s, as %s says", l.Caller, outputOptions, includeKey, guide)
	if l.Caller == Web {
		keys, fix = []string{includeKey},
			fmt.Sprintf("list the operationIds that the screens call in %s, as %s says", includeKey, screenGuide)
	}
	l.Line = 1
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		l.problem, l.problemRule, l.problemLine, l.problemFix = "the file does not parse: "+oneLine(err.Error()), RuleParse, 1, "correct the YAML"
		if m := errorLine.FindStringSubmatch(err.Error()); m != nil {
			l.problemLine, _ = strconv.Atoi(m[1])
		}
		return l
	}
	n := &root
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		n = root.Content[0]
	}
	for _, k := range keys {
		next, line := member(n, k)
		if next == nil {
			l.problem, l.problemRule, l.problemLine, l.problemFix = missing(l, strings.Join(keys, ".")), RuleNoList, l.Line, fix
			return l
		}
		n, l.Line = next, line
	}
	if n.Kind != yaml.SequenceNode || len(n.Content) == 0 {
		l.problem, l.problemRule, l.problemLine, l.problemFix = includeKey+" is not a list of at least one operationId", RuleNoList, l.Line, fix
		return l
	}
	for i, entry := range n.Content {
		if entry.Kind != yaml.ScalarNode || entry.Tag != "!!str" {
			l.problem, l.problemRule, l.problemLine, l.problemFix = fmt.Sprintf("entry %d of %s is not an operationId", i+1, includeKey), RuleNoList, entry.Line, fix
			l.Operations = nil
			return l
		}
		l.Operations = append(l.Operations, Operation{ID: entry.Value, Line: entry.Line})
	}
	return l
}

// missing says what follows from a file of a client that holds no list.
func missing(l List, keys string) string {
	if l.Caller == Web {
		return fmt.Sprintf("the list has no %s, so the types of the API of %s that make gen writes for the frontend hold no operation", keys, l.API)
	}
	return fmt.Sprintf("%s has a client of the API of %s, and its configuration lists no operations in %s, so the client holds every operation of the API, "+
		"and a change to any of them changes %s", l.Caller, l.API, keys, l.Caller)
}

// checkLists checks each list against the document of its API: the list can
// be read, and names operations of the document, each once. The frontend has
// a list of each API whose types a module imports. A list of an API without
// a document that parses is left to the check of the generated code and to
// lint-contracts.
func checkLists(docs []Document, lists []List, imports []client) []finding.Finding {
	parsed := map[string]Document{}
	for _, doc := range docs {
		if doc.parsed() {
			parsed[doc.Context] = doc
		}
	}
	var findings []finding.Finding
	listed := map[string]bool{}
	for _, l := range lists {
		if l.Caller == Web {
			listed[l.API] = true
		}
		if doc, ok := parsed[l.API]; ok {
			findings = append(findings, checkList(l, doc)...)
		}
	}
	for _, c := range imports {
		if _, ok := parsed[c.api]; !ok || listed[c.api] {
			continue
		}
		p := fmt.Sprintf(frontendList, c.api)
		findings = append(findings, newFinding(c.path, c.line, RuleNoList,
			fmt.Sprintf("the frontend imports the types of the API of %s, and does not list the operations of the API that it calls in %s, "+
				"so make gen writes no types of the API", c.api, p),
			fmt.Sprintf("list the operationIds that the screens call in %s of %s, as %s says", includeKey, p, screenGuide)))
	}
	return findings
}

// checkList checks one list against the document of its API.
func checkList(l List, doc Document) []finding.Finding {
	if l.problem != "" {
		return []finding.Finding{newFinding(l.Path, l.problemLine, l.problemRule, l.problem, l.problemFix)}
	}
	var findings []finding.Finding
	seen := map[string]bool{}
	for _, op := range l.Operations {
		switch {
		case seen[op.ID]:
			findings = append(findings, newFinding(l.Path, op.Line, RuleDuplicate,
				fmt.Sprintf("%s lists %s twice", includeKey, op.ID), "list each operation once"))
		case !slices.Contains(doc.Operations, op.ID):
			findings = append(findings, newFinding(l.Path, op.Line, RuleUnknownOperation,
				fmt.Sprintf("%s lists %q, and no operation of %s has that operationId (%s), so the client cannot call it",
					includeKey, op.ID, doc.Path, knownOperations(doc.Operations)),
				fmt.Sprintf("write the operationId as %s has it, or take %s out of the list", doc.Path, op.ID)))
		}
		seen[op.ID] = true
	}
	return findings
}

// knownOperations lists the operations of a document for a message.
func knownOperations(ids []string) string {
	if len(ids) == 0 {
		return "it has none"
	}
	return "it has " + strings.Join(ids, ", ")
}
