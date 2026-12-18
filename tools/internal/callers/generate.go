package callers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// listFile holds the list of callers of the API of a context in its code,
// next to the server that oapi-codegen generates in adapter/http: the API
// builds the verifier of its tokens from it (TPL-0030, TPL-0033). Generate
// writes it for each context with an API document and that server.
const listFile = contextsDir + "/%s/internal/adapter/" + serverAdapter + "/callers.gen.go"

// apisFile holds the APIs that a caller may call, for web and for each
// context of the repository: the contexts whose API documents name it in
// x-callers. The unit of the caller in infra/live/ reads it, and creates the
// rules of the security groups that let its tasks reach those APIs and let
// the APIs accept them, and no other (TPL-0033). A caller that may call no
// API has the file too, with an empty list, so that every unit reads its
// file in the same way.
const apisFile = "infra/callers/%s.gen.json"

// Generate writes the files that follow from the list of callers of each API
// document into root, and removes those that nothing generates any more: the
// list of a context that has no API document, or no server of it, and the
// APIs of a caller that is neither web nor a context. It writes nothing when
// a document has a finding of Lint, and returns the findings.
func Generate(root *os.Root) ([]finding.Finding, error) {
	wanted, findings, err := generated(root.FS())
	if err != nil || len(findings) > 0 {
		return findings, err
	}
	for _, p := range sortedKeys(wanted) {
		if err := root.MkdirAll(path.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := root.WriteFile(p, wanted[p].content, 0o644); err != nil {
			return nil, err
		}
	}
	existing, err := existingFiles(root.FS())
	if err != nil {
		return nil, err
	}
	for _, p := range existing {
		if _, ok := wanted[p]; ok {
			continue
		}
		if err := root.Remove(p); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// Stale compares the files in fsys with what Generate would write now.
func Stale(fsys fs.FS) ([]finding.Finding, error) {
	wanted, findings, err := generated(fsys)
	if err != nil || len(findings) > 0 {
		return findings, err
	}
	for _, p := range sortedKeys(wanted) {
		file := wanted[p]
		content, err := fs.ReadFile(fsys, p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			findings = append(findings, newFinding(file.missingAt, 1, RuleMissing, file.missing, "run make gen"))
		case err != nil:
			return nil, err
		case !bytes.Equal(content, file.content):
			findings = append(findings, newFinding(p, 1, RuleStale,
				"the generated file is not what the generator writes from "+file.source, "run make gen"))
		}
	}
	existing, err := existingFiles(fsys)
	if err != nil {
		return nil, err
	}
	for _, p := range existing {
		if _, ok := wanted[p]; !ok {
			findings = append(findings, newFinding(p, 1, RuleNoDocument, unwanted(p), "run make gen"))
		}
	}
	return findings, nil
}

// generatedFile is a file that follows from the API documents.
type generatedFile struct {
	// source names what the file follows from.
	source string
	// missingAt and missing are the place and the message of the finding for
	// a file that does not exist.
	missingAt string
	missing   string
	content   []byte
}

// generated returns every file that Generate writes, by its path, or the
// findings of Lint, which leave a list that nothing can be written from.
func generated(fsys fs.FS) (map[string]generatedFile, []finding.Finding, error) {
	docs, err := Documents(fsys)
	if err != nil {
		return nil, nil, err
	}
	contexts, err := Contexts(fsys)
	if err != nil {
		return nil, nil, err
	}
	var findings []finding.Finding
	for _, doc := range docs {
		findings = append(findings, lintDocument(doc, contexts)...)
	}
	if len(findings) > 0 {
		return nil, findings, nil
	}
	files := map[string]generatedFile{}
	for _, doc := range docs {
		config, err := fs.ReadFile(fsys, fmt.Sprintf(clientConfig, doc.Context, serverAdapter))
		if errors.Is(err, fs.ErrNotExist) {
			// The context has no server yet: nothing reads the list.
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		content, err := listGo(doc, packageOf(config))
		if err != nil {
			return nil, nil, err
		}
		p := fmt.Sprintf(listFile, doc.Context)
		files[p] = generatedFile{
			source:    doc.Path,
			missingAt: doc.Path,
			missing:   fmt.Sprintf("the API has its server in %s, and %s, which follows from this document, does not exist", path.Dir(p), p),
			content:   content,
		}
	}
	for caller, apis := range callable(docs, contexts) {
		content, err := apisJSON(caller, apis)
		if err != nil {
			return nil, nil, err
		}
		p := fmt.Sprintf(apisFile, caller)
		files[p] = generatedFile{
			source:    key + " of the API documents in " + documentsDir + "/",
			missingAt: p,
			missing:   fmt.Sprintf("the unit of %s in infra/live/ reads from this file the APIs that it may call, and the file does not exist", caller),
			content:   content,
		}
	}
	return files, nil, nil
}

// callable returns the APIs that web and each context may call, by the
// caller: the contexts whose documents name the caller in x-callers, sorted.
// A document counts when its context is a context of the repository: until
// the context has its directory, it has no unit, and no group that a rule
// could name.
func callable(docs []Document, contexts []string) map[string][]string {
	apis := map[string][]string{Web: {}}
	for _, c := range contexts {
		apis[c] = []string{}
	}
	for _, doc := range docs {
		if !slices.Contains(contexts, doc.Context) {
			continue
		}
		for _, name := range doc.Names() {
			apis[name] = append(apis[name], doc.Context)
		}
	}
	for _, list := range apis {
		slices.Sort(list)
	}
	return apis
}

// existingFiles returns the files of fsys at the paths that Generate writes.
func existingFiles(fsys fs.FS) ([]string, error) {
	var files []string
	for _, pattern := range []string{listFile, apisFile} {
		matches, err := fs.Glob(fsys, fmt.Sprintf(pattern, "*"))
		if err != nil {
			return nil, err
		}
		files = append(files, matches...)
	}
	return files, nil
}

// unwanted says why nothing generates the file at p, one of existingFiles.
func unwanted(p string) string {
	if path.Dir(p) == path.Dir(apisFile) {
		caller := strings.TrimSuffix(path.Base(p), strings.TrimPrefix(apisFile, path.Dir(apisFile)+"/%s"))
		return fmt.Sprintf("nothing generates this file: %s is neither web nor a context of this repository, a directory of %s/", caller, contextsDir)
	}
	return "nothing generates this file: its context has no API document, or no server of it in adapter/" + serverAdapter
}

// packageOf returns the package that the configuration of oapi-codegen
// generates its server into, and that of its directory when it names none.
func packageOf(config []byte) string {
	var settings struct {
		Package string `yaml:"package"`
	}
	if err := yaml.Unmarshal(config, &settings); err != nil || settings.Package == "" {
		return serverAdapter
	}
	return settings.Package
}

// listGo is the Go file with the list of callers of the API, which its
// handler hands to apitoken.Trust.
func listGo(doc Document, pkg string) ([]byte, error) {
	quoted := make([]string, 0, len(doc.Callers))
	for _, name := range doc.Names() {
		quoted = append(quoted, fmt.Sprintf("%q", name))
	}
	source := fmt.Sprintf(`// Code generated by tools/cmd/callers from %s. DO NOT EDIT.

package %s

// audience names this API in the tokens that it accepts: the name of its
// context (TPL-0030).
const audience = %q

// callers are the issuers whose tokens this API trusts, and no other: the
// callers that x-callers of its API document names. web speaks for people,
// and a context calls as its process (TPL-0033).
var callers = []string{%s}
`, doc.Path, pkg, doc.Context, strings.Join(quoted, ", "))
	return format.Source([]byte(source))
}

// apisJSON is what the unit of a caller reads: the APIs that it may call, by
// the name of their context. Terraform leaves the comment out.
func apisJSON(caller string, apis []string) ([]byte, error) {
	data, err := json.MarshalIndent(struct {
		Comment string   `json:"$comment"`
		APIs    []string `json:"apis"`
	}{
		Comment: fmt.Sprintf("Generated by make gen from %s of the API documents in %s/: the APIs whose documents name %s (TPL-0033); do not edit.",
			key, documentsDir, caller),
		APIs: apis,
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// sortedKeys returns the keys of m in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
