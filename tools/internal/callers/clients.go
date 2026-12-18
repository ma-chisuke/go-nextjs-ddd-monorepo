package callers

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

const (
	// clientConfig is the configuration of oapi-codegen with which a context
	// generates a client of the API of another context:
	// backend/internal/<context>/internal/adapter/<other>/oapi-codegen.yaml,
	// as tools/scripts/gen-backend.sh reads it. In adapter/http, the same
	// file generates the server of the context's own API.
	clientConfig = contextsDir + "/%s/internal/adapter/%s/oapi-codegen.yaml"
	// serverAdapter is the adapter of a context that serves its own API.
	serverAdapter = "http"
	// frontendDir holds the modules of the frontend.
	frontendDir = "frontend/src"
	// typesFile holds the types that openapi-typescript generates from the
	// API document of a context, for the frontend
	// (tools/scripts/gen-frontend.sh).
	typesFile = frontendDir + "/lib/api/%s.gen.ts"
	// clientsModule holds the clients of the APIs in the frontend.
	clientsModule = frontendDir + "/lib/api/server/clients.ts"
	// screenGuide says how the frontend gets a client of an API.
	screenGuide = "docs/guides/add-a-screen.md"
)

// client is a client of the API of a context: a context that generates one
// from the document of the API, or a module of the frontend that imports the
// types generated from it.
type client struct {
	// caller is the name of the caller: a context, or web.
	caller string
	// api is the context whose API the client calls.
	api string
	// path and line are where the client is: the configuration of
	// oapi-codegen, the import of the module, or the list of the frontend.
	path string
	line int
	// listed is true for a list of the frontend.
	listed bool
}

// Clients checks that the list of callers of each API document agrees with
// the clients of the API in fsys. A context has a client of an API when it
// generates one from the document: its adapter of that context holds an
// oapi-codegen.yaml. The frontend has a client of an API when a module of
// frontend/src/ imports the types generated from the document,
// lib/api/<context>.gen.ts, or when it lists operations of the API,
// lib/api/<context>.operations.yaml: only a module that calls the API, or
// reads what it answers, imports the types. Each client must be named, and
// each name must have a client that a context generates or a module of the
// frontend imports. A document whose list Lint refuses is left to Lint, and
// a client of a context without a document to the check of the generated
// code.
//
// Clients also checks the list of the operations of each client (Lists): it
// can be read, and it names operations of the document, each once; and the
// frontend lists the operations of each API whose types a module imports.
func Clients(fsys fs.FS) ([]finding.Finding, error) {
	docs, err := Documents(fsys)
	if err != nil {
		return nil, err
	}
	contexts, err := Contexts(fsys)
	if err != nil {
		return nil, err
	}
	valid := map[string]Document{}
	for _, doc := range docs {
		if len(lintDocument(doc, contexts)) == 0 {
			valid[doc.Context] = doc
		}
	}
	clients, err := backendClients(fsys)
	if err != nil {
		return nil, err
	}
	frontend, err := frontendClients(fsys)
	if err != nil {
		return nil, err
	}
	lists, err := Lists(fsys)
	if err != nil {
		return nil, err
	}
	findings := checkLists(docs, lists, frontend)

	clients = append(clients, frontend...)
	for _, l := range lists {
		if l.Caller == Web {
			clients = append(clients, client{caller: Web, api: l.API, path: l.Path, line: l.Line, listed: true})
		}
	}
	// A list of the frontend that no module uses is no client that a name
	// needs.
	has := map[[2]string]bool{}
	for _, c := range clients {
		if !c.listed {
			has[[2]string{c.caller, c.api}] = true
		}
		doc, ok := valid[c.api]
		if !ok || slices.Contains(doc.Names(), c.caller) {
			continue
		}
		findings = append(findings, notNamed(c, doc))
	}
	for _, doc := range docs {
		if _, ok := valid[doc.Context]; !ok {
			continue
		}
		for _, c := range doc.Callers {
			if !has[[2]string{c.Name, doc.Context}] {
				findings = append(findings, noClient(doc, c))
			}
		}
	}
	return findings, nil
}

// notNamed is the finding of a client whose caller the document of the API
// does not name.
func notNamed(c client, doc Document) finding.Finding {
	if c.listed {
		return newFinding(c.path, c.line, RuleNotNamed,
			fmt.Sprintf("the frontend lists operations of the API of %s, and %s does not name web in %s, so the API refuses the tokens of the frontend with 401",
				c.api, doc.Path, key),
			fmt.Sprintf("add web to %s of %s, or remove the list", key, doc.Path))
	}
	if c.caller == Web {
		return newFinding(c.path, c.line, RuleNotNamed,
			fmt.Sprintf("the frontend imports the types of the API of %s, and %s does not name web in %s, so the API refuses the tokens of the frontend with 401",
				c.api, doc.Path, key),
			fmt.Sprintf("add web to %s of %s, or remove the import", key, doc.Path))
	}
	return newFinding(c.path, c.line, RuleNotNamed,
		fmt.Sprintf("%s has a client of the API of %s, and %s does not name %s in %s, so the API refuses the tokens of %s with 401",
			c.caller, c.api, doc.Path, c.caller, key, c.caller),
		fmt.Sprintf("add %s to %s of %s, or remove the client", c.caller, key, doc.Path))
}

// noClient is the finding of a caller that the document names and that has
// no client of the API.
func noClient(doc Document, c Caller) finding.Finding {
	if c.Name == Web {
		return newFinding(doc.Path, c.Line, RuleNoClient,
			fmt.Sprintf("%s names web, and no module of %s/ imports the types of this API, %s",
				key, frontendDir, fmt.Sprintf(typesFile, doc.Context)),
			fmt.Sprintf("list the operations that the screens call in %s, and call them through a client of %s, as %s says, or take web out of %s",
				fmt.Sprintf(frontendList, doc.Context), clientsModule, screenGuide, key))
	}
	return newFinding(doc.Path, c.Line, RuleNoClient,
		fmt.Sprintf("%s names %s, and %s has no client of this API, %s",
			key, c.Name, c.Name, fmt.Sprintf(clientConfig, c.Name, doc.Context)),
		fmt.Sprintf("give %s its client, as %s says, or take %s out of %s", c.Name, guide, c.Name, key))
}

// ContextClient is a client that a context generates from the API document
// of another context: the context calls that API.
type ContextClient struct {
	// Context is the context that calls.
	Context string
	// API is the context whose API the client calls.
	API string
	// Path is the configuration of oapi-codegen that generates the client,
	// from the root of the repository.
	Path string
}

// ContextClients returns the client of each context that generates one from
// the API document of another context, in the order of their paths, as
// Clients finds them. The server of a context's own API is no client, and
// neither is a module of the frontend.
func ContextClients(fsys fs.FS) ([]ContextClient, error) {
	clients, err := backendClients(fsys)
	if err != nil {
		return nil, err
	}
	out := make([]ContextClient, 0, len(clients))
	for _, c := range clients {
		out = append(out, ContextClient{Context: c.caller, API: c.api, Path: c.path})
	}
	return out, nil
}

// backendClients returns the client of each context that generates one from
// the document of another.
func backendClients(fsys fs.FS) ([]client, error) {
	configs, err := fs.Glob(fsys, fmt.Sprintf(clientConfig, "*", "*"))
	if err != nil {
		return nil, err
	}
	var clients []client
	for _, config := range configs {
		parts := strings.Split(config, "/")
		// backend/internal/<context>/internal/adapter/<other>/oapi-codegen.yaml
		caller, api := parts[2], parts[5]
		if api == serverAdapter {
			continue
		}
		clients = append(clients, client{caller: caller, api: api, path: config, line: 1})
	}
	return clients, nil
}

// moduleExtensions are the extensions of the modules of the frontend.
var moduleExtensions = []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}

// importFrom finds the module that a line imports or exports from: `from
// "<module>"`, `import "<module>"`, and `import("<module>")`.
var importFrom = regexp.MustCompile(`(?:\bfrom|\bimport)\s*\(?\s*["']([^"']+)["']`)

// generatedTypes is a path of the generated types of an API, without the
// extension.
var generatedTypes = regexp.MustCompile(`^` + regexp.QuoteMeta(frontendDir) + `/lib/api/([a-z][a-z0-9-]*)\.gen$`)

// frontendClients returns each import of the generated types of an API in a
// module of the frontend. The generated types themselves are no client.
func frontendClients(fsys fs.FS) ([]client, error) {
	var clients []client
	err := fs.WalkDir(fsys, frontendDir, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		if !slices.Contains(moduleExtensions, path.Ext(p)) || strings.HasSuffix(p, ".gen.ts") {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		clients = append(clients, imports(p, data)...)
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return clients, err
}

// imports returns the imports of generated types in the module at p. A line
// that starts a comment is no import, such as an example in the comment of a
// starter file.
func imports(p string, data []byte) []client {
	var clients []client
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for n := 1; scanner.Scan(); n++ {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") || strings.HasPrefix(line, "*") {
			continue
		}
		for _, m := range importFrom.FindAllStringSubmatch(line, -1) {
			if api, ok := typesOf(p, m[1]); ok {
				clients = append(clients, client{caller: Web, api: api, path: p, line: n})
			}
		}
	}
	return clients
}

// typesOf returns the context whose generated types the module that the
// module at p imports holds: a path from the alias @/ of frontend/src/, or
// relative to the module.
func typesOf(p, module string) (string, bool) {
	var target string
	switch {
	case strings.HasPrefix(module, "@/"):
		target = path.Join(frontendDir, strings.TrimPrefix(module, "@/"))
	case strings.HasPrefix(module, "./"), strings.HasPrefix(module, "../"):
		target = path.Join(path.Dir(p), module)
	default:
		return "", false
	}
	if ext := path.Ext(target); slices.Contains(moduleExtensions, ext) {
		target = strings.TrimSuffix(target, ext)
	}
	m := generatedTypes.FindStringSubmatch(target)
	if m == nil {
		return "", false
	}
	return m[1], true
}
