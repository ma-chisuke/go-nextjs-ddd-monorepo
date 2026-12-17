package events

import (
	"errors"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// asyncAPI is an AsyncAPI document, as far as Lint reads it: its messages and
// the files that their payloads refer to.
type asyncAPI struct {
	path string
	// missing tells that the document does not exist.
	missing bool
	// parseError says why the document does not parse, at parseLine.
	parseError string
	parseLine  int
	// top is the top node of a document that parses.
	top      *yaml.Node
	messages []message
}

// message is a message of an AsyncAPI document: a mapping with a name and a
// payload, wherever it is in the document.
type message struct {
	name string
	line int
	// refs holds the files that the payload refers to, directly or through a
	// reference inside the document, as paths from the root of the repository.
	refs []string
	// lacks holds the attributes of the envelope that the payload does not
	// declare as every event carries them (envelopeLacks).
	lacks []string
}

// The extension attributes of CloudEvents that the envelope of every event of
// a publisher defines (TPL-0031). It requires the ones in requiredAttributes
// too, and an event may come without the ones in optionalAttributes: nothing
// fills traceparent yet.
var (
	requiredAttributes = []string{"sequence", "factid"}
	optionalAttributes = []string{"traceparent"}
)

// errorLine finds the line in an error of the YAML parser.
var errorLine = regexp.MustCompile(`line (\d+)`)

// loadAsyncAPI reads the AsyncAPI document at p.
func loadAsyncAPI(fsys fs.FS, p string) (*asyncAPI, error) {
	doc := &asyncAPI{path: p}
	data, err := fs.ReadFile(fsys, p)
	if errors.Is(err, fs.ErrNotExist) {
		doc.missing = true
		return doc, nil
	}
	if err != nil {
		return nil, err
	}
	top, err := parseYAML(data)
	if err != nil {
		doc.parseError = oneLine(err.Error())
		doc.parseLine = 1
		if m := errorLine.FindStringSubmatch(err.Error()); m != nil {
			doc.parseLine, _ = strconv.Atoi(m[1])
		}
		return doc, nil
	}
	doc.top = top
	dir := path.Dir(p)
	visitNodes(top, map[*yaml.Node]bool{}, func(n *yaml.Node) {
		name, payload := member(n, "name"), member(n, "payload")
		if n.Kind != yaml.MappingNode || name == nil || name.Kind != yaml.ScalarNode || payload == nil {
			return
		}
		m := message{name: name.Value, line: n.Line, lacks: envelopeLacks(payload, top)}
		visitNodes(payload, map[*yaml.Node]bool{}, func(n *yaml.Node) {
			ref := member(n, "$ref")
			if ref == nil || ref.Kind != yaml.ScalarNode {
				return
			}
			if file, ok := refFile(dir, ref.Value); ok {
				m.refs = append(m.refs, file)
			}
		}, top)
		doc.messages = append(doc.messages, m)
	}, nil)
	return doc, nil
}

// envelopeLacks returns the attributes of requiredAttributes that a payload
// does not both define in properties and name in required, and those of
// optionalAttributes that it does not define. It reads the payload as an
// envelope: the schema itself, the schemas of its allOf, and
// the schemas that these refer to inside the document, at any depth. It does
// not look into a property, so an attribute of the data does not count.
func envelopeLacks(payload, document *yaml.Node) []string {
	defined, required, seen := map[string]bool{}, map[string]bool{}, map[*yaml.Node]bool{}
	var visit func(n *yaml.Node)
	visit = func(n *yaml.Node) {
		for n != nil && n.Kind == yaml.AliasNode {
			n = n.Alias
		}
		if n == nil || n.Kind != yaml.MappingNode || seen[n] {
			return
		}
		seen[n] = true
		if properties := member(n, "properties"); properties != nil && properties.Kind == yaml.MappingNode {
			for i := 0; i < len(properties.Content); i += 2 {
				defined[properties.Content[i].Value] = true
			}
		}
		if names := member(n, "required"); names != nil && names.Kind == yaml.SequenceNode {
			for _, name := range names.Content {
				required[name.Value] = true
			}
		}
		if ref := member(n, "$ref"); ref != nil && strings.HasPrefix(ref.Value, "#") {
			visit(lookup(document, ref.Value[1:]))
		}
		if all := member(n, "allOf"); all != nil && all.Kind == yaml.SequenceNode {
			for _, schema := range all.Content {
				visit(schema)
			}
		}
	}
	visit(payload)
	var lacks []string
	for _, attribute := range requiredAttributes {
		if !defined[attribute] || !required[attribute] {
			lacks = append(lacks, attribute)
		}
	}
	for _, attribute := range optionalAttributes {
		if !defined[attribute] {
			lacks = append(lacks, attribute)
		}
	}
	return lacks
}

// parseYAML parses a YAML document and returns its top node.
func parseYAML(data []byte) (*yaml.Node, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		return root.Content[0], nil
	}
	return &root, nil
}

// visitNodes calls visit for n and every node inside it, each once. With a
// document, it also follows the references inside that document ("#/...").
func visitNodes(n *yaml.Node, seen map[*yaml.Node]bool, visit func(*yaml.Node), document *yaml.Node) {
	if n == nil || seen[n] {
		return
	}
	seen[n] = true
	if n.Kind == yaml.AliasNode {
		visitNodes(n.Alias, seen, visit, document)
		return
	}
	visit(n)
	if document != nil {
		if ref := member(n, "$ref"); ref != nil && strings.HasPrefix(ref.Value, "#") {
			visitNodes(lookup(document, ref.Value[1:]), seen, visit, document)
		}
	}
	for _, child := range n.Content {
		visitNodes(child, seen, visit, document)
	}
}

// member returns the value of key in a mapping node, or nil.
func member(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// lookup returns the node at a JSON pointer (RFC 6901) in the fragment of a
// URI, or nil when there is none.
func lookup(document *yaml.Node, fragment string) *yaml.Node {
	tokens, ok := pointerTokens(fragment)
	if !ok {
		return nil
	}
	n := document
	for _, token := range tokens {
		n = step(n, token)
	}
	return n
}

// pointerTokens returns the tokens of a JSON pointer (RFC 6901) in the
// fragment of a URI, and false when the fragment is no pointer.
func pointerTokens(fragment string) ([]string, bool) {
	ptr, err := url.PathUnescape(fragment)
	if err != nil || (ptr != "" && !strings.HasPrefix(ptr, "/")) {
		return nil, false
	}
	tokens := strings.Split(ptr, "/")[1:]
	for i, token := range tokens {
		tokens[i] = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
	}
	return tokens, true
}

// step returns the node that a token of a JSON pointer names inside n, or nil.
func step(n *yaml.Node, token string) *yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	switch {
	case n == nil:
		return nil
	case n.Kind == yaml.MappingNode:
		return member(n, token)
	case n.Kind == yaml.SequenceNode:
		i, err := strconv.Atoi(token)
		if err != nil || i < 0 || i >= len(n.Content) {
			return nil
		}
		return n.Content[i]
	}
	return nil
}

// refFile returns the file that a reference names, as a path from the root
// of the repository, when it names a file next to the document at dir.
func refFile(dir, ref string) (string, bool) {
	file, _, _ := strings.Cut(ref, "#")
	if file == "" || strings.Contains(file, ":") || strings.HasPrefix(file, "/") {
		return "", false
	}
	return path.Join(dir, file), true
}
