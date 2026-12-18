package events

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

// Subscription is what a context receives, as its AsyncAPI document says: the
// events of every operation with the action receive (TPL-0031).
type Subscription struct {
	// Context is the consuming context, after which its document is named.
	Context string
	// Document is the path of the document.
	Document string
	// Sources holds the CloudEvents source of each publisher, which is the
	// address of its channel, in order and each once.
	Sources []string
	// Types holds the CloudEvents type of each event, in order and each once.
	Types []string
	// RetentionDays is for how many days the context keeps the personal data
	// of these events, and 0 when its document does not say (retentions).
	RetentionDays int
}

// typeName is the type of an event in its CloudEvents envelope, as
// event.eventType writes it: its context, its name, and its version.
var typeName = regexp.MustCompile(`^([a-z]+)\.([A-Z][A-Za-z0-9]*)\.v([1-9][0-9]*)$`)

// Type is the type of an event in its CloudEvents envelope,
// <context>.<Name>.v<N>, in its parts.
type Type struct {
	// Context is the context that publishes the event.
	Context string
	// Name is the name of the event, in UpperCamelCase.
	Name string
	// Version is the version of the event, from 1.
	Version int
}

// ParseType returns the parts of the type of an event, and false for a
// string of another form. Every type of a Subscription has this form.
func ParseType(s string) (Type, bool) {
	m := typeName.FindStringSubmatch(s)
	if m == nil {
		return Type{}, false
	}
	version, err := strconv.Atoi(m[3])
	if err != nil {
		return Type{}, false
	}
	return Type{Context: m[1], Name: m[2], Version: version}, true
}

// Subscriptions returns the subscription of each context whose AsyncAPI
// document in fsys receives an event, by context. An operation that does not
// lead to an event of a publisher is a finding, and so is a document that
// does not parse; what it would subscribe to is then missing from the result.
func Subscriptions(fsys fs.FS) ([]Subscription, []finding.Finding, error) {
	return subscriptions(newLibrary(fsys))
}

func subscriptions(lib *library) ([]Subscription, []finding.Finding, error) {
	entries, err := fs.ReadDir(lib.fsys, contractsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var subs []Subscription
	var findings []finding.Finding
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), asyncAPISuffix)
		if entry.IsDir() || !ok {
			continue
		}
		doc, err := lib.load(contractsDir + "/" + entry.Name())
		if err != nil {
			return nil, nil, err
		}
		if doc.parseError != "" {
			findings = append(findings, parseFinding(doc))
			continue
		}
		sub := Subscription{Context: name, Document: doc.path}
		broken, err := lib.receive(doc, &sub)
		if err != nil {
			return nil, nil, err
		}
		findings = append(findings, broken...)
		if len(sub.Types) == 0 {
			continue
		}
		slices.Sort(sub.Sources)
		sub.Sources = slices.Compact(sub.Sources)
		slices.Sort(sub.Types)
		sub.Types = slices.Compact(sub.Types)
		subs = append(subs, sub)
	}
	return subs, findings, nil
}

// receive adds what the receive operations of doc name to sub, and returns a
// finding for each operation that does not lead to an event.
func (l *library) receive(doc *asyncAPI, sub *Subscription) ([]finding.Finding, error) {
	operations := member(doc.top, "operations")
	if operations == nil || operations.Kind != yaml.MappingNode {
		return nil, nil
	}
	var findings []finding.Finding
	for i := 0; i+1 < len(operations.Content); i += 2 {
		key := operations.Content[i]
		source, types, err := l.operation(place{doc: doc, node: operations.Content[i+1]})
		var broken *brokenError
		if errors.As(err, &broken) {
			f := newFinding(doc.path, key.Line, RuleSubscription,
				fmt.Sprintf("the operation %s receives no event of a publisher: %s", key.Value, broken.reason),
				"refer to the channel of the publisher and to messages of that channel, "+
					"as contracts/events/notification.asyncapi.yaml does")
			f.See = seeSubscription
			findings = append(findings, f)
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(types) > 0 {
			sub.Sources = append(sub.Sources, source)
			sub.Types = append(sub.Types, types...)
		}
	}
	return findings, nil
}

// operation returns the source and the types of the events that an operation
// receives, and nothing for an operation that sends. An operation without
// messages receives every message of its channel, as AsyncAPI 3.0 says.
func (l *library) operation(at place) (source string, types []string, err error) {
	op, err := l.resolve(at)
	if err != nil {
		return "", nil, err
	}
	if scalar(member(op.node, "action")) != "receive" {
		return "", nil, nil
	}
	channel, err := l.resolve(place{doc: op.doc, node: member(op.node, "channel")})
	if err != nil {
		return "", nil, err
	}
	source = scalar(member(channel.node, "address"))
	if source == "" {
		return "", nil, &brokenError{"its channel has no address, which is the source of the events"}
	}
	messages := place{doc: op.doc, node: member(op.node, "messages")}
	if messages.node == nil {
		messages = place{doc: channel.doc, node: member(channel.node, "messages")}
	}
	for _, node := range elements(messages.node) {
		message, err := l.resolve(place{doc: messages.doc, node: node})
		if err != nil {
			return "", nil, err
		}
		name := scalar(member(message.node, "name"))
		m := typeName.FindStringSubmatch(name)
		if m == nil {
			return "", nil, &brokenError{fmt.Sprintf("the name of a message is %q, not the type of an event, <context>.<Name>.v<N>", name)}
		}
		if want := "/contexts/" + m[1]; source != want {
			return "", nil, &brokenError{fmt.Sprintf("the address of its channel is %s, and the source of %s is %s", source, name, want)}
		}
		types = append(types, name)
	}
	if len(types) == 0 {
		return "", nil, &brokenError{"its channel has no message"}
	}
	return source, types, nil
}

// library reads the AsyncAPI documents of a repository, each once.
type library struct {
	fsys      fs.FS
	documents map[string]*asyncAPI
}

func newLibrary(fsys fs.FS) *library {
	return &library{fsys: fsys, documents: map[string]*asyncAPI{}}
}

// load returns the document at p, which may be missing or may not parse.
func (l *library) load(p string) (*asyncAPI, error) {
	if doc, ok := l.documents[p]; ok {
		return doc, nil
	}
	doc, err := loadAsyncAPI(l.fsys, p)
	if err != nil {
		return nil, err
	}
	l.documents[p] = doc
	return doc, nil
}

// place is a node of a document. The references at the node are relative to
// the document.
type place struct {
	doc  *asyncAPI
	node *yaml.Node
}

// brokenError says why a reference leads to no event.
type brokenError struct {
	reason string
}

func (e *brokenError) Error() string {
	return e.reason
}

// maxReferences is how many references in a row resolve follows. A chain that
// is longer goes in a circle.
const maxReferences = 32

// resolve follows the references at a place, inside its document and to the
// documents next to it, until it reaches a value.
func (l *library) resolve(at place) (place, error) {
	for range maxReferences {
		for at.node != nil && at.node.Kind == yaml.AliasNode {
			at.node = at.node.Alias
		}
		if at.node == nil {
			return place{}, &brokenError{"it names no channel"}
		}
		ref := scalar(member(at.node, "$ref"))
		if ref == "" {
			return at, nil
		}
		next, err := l.follow(at.doc, ref)
		if err != nil {
			return place{}, err
		}
		at = next
	}
	return place{}, &brokenError{"its references go in a circle"}
}

// follow returns the place that a reference in doc names. A step of the
// pointer may itself be a reference, as the channel of a consumer is, whose
// messages are in the document of the publisher.
func (l *library) follow(doc *asyncAPI, ref string) (place, error) {
	missing := &brokenError{fmt.Sprintf("%s in %s names nothing", ref, doc.path)}
	_, fragment, _ := strings.Cut(ref, "#")
	if !strings.HasPrefix(ref, "#") {
		file, ok := refFile(contractsDir, ref)
		if !ok {
			return place{}, missing
		}
		next, err := l.load(file)
		if err != nil {
			return place{}, err
		}
		if next.missing || next.parseError != "" {
			return place{}, missing
		}
		doc = next
	}
	tokens, ok := pointerTokens(fragment)
	if !ok {
		return place{}, missing
	}
	at := place{doc: doc, node: doc.top}
	for _, token := range tokens {
		parent, err := l.resolve(at)
		if err != nil {
			return place{}, err
		}
		at = place{doc: parent.doc, node: step(parent.node, token)}
		if at.node == nil {
			return place{}, missing
		}
	}
	return at, nil
}

// elements returns the entries of a sequence, or the values of a mapping.
func elements(n *yaml.Node) []*yaml.Node {
	switch {
	case n == nil:
		return nil
	case n.Kind == yaml.SequenceNode:
		return n.Content
	case n.Kind == yaml.MappingNode:
		var values []*yaml.Node
		for i := 1; i < len(n.Content); i += 2 {
			values = append(values, n.Content[i])
		}
		return values
	}
	return nil
}

// scalar returns the value of a scalar node, and "" for any other.
func scalar(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}
