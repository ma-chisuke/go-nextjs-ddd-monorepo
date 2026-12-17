package events

import (
	_ "embed" // The YAML fixtures are files in testdata.
	"reflect"
	"testing"
)

// messagesAsyncAPI has messages in a channel and in components, with
// references inside the document, a cycle, an escaped name, and a reference
// to the network.
//
//go:embed testdata/messages.asyncapi.yaml
var messagesAsyncAPI string

// lookupYAML has an alias and a key with the characters that a JSON pointer
// escapes.
//
//go:embed testdata/lookup.yaml
var lookupYAML string

func TestLoadAsyncAPIFindsMessagesAndTheirFiles(t *testing.T) {
	doc, err := loadAsyncAPI(repository(map[string]string{fixtureAsyncAPI: messagesAsyncAPI}), fixtureAsyncAPI)
	if err != nil {
		t.Fatal(err)
	}
	// The payloads of the fixture have no envelope.
	all := []string{"sequence", "factid", "traceparent"}
	want := []message{
		{name: "facility.RoomOpened.v1", line: 6, refs: []string{"contracts/events/facility/RoomOpened.v1.json"}, lacks: all},
		{name: "facility.RoomCleaned.v1", line: 14, refs: []string{"contracts/events/facility/RoomCleaned.v1.json"}, lacks: all},
		{name: "facility.RoomLooped.v1", line: 18, refs: []string{"contracts/events/facility/RoomLooped.v1.json"}, lacks: all},
		{name: "facility.RoomEscaped.v1", line: 22, refs: []string{"contracts/events/facility/RoomEscaped.v1.json"}, lacks: all},
		{name: "facility.RoomRemote.v1", line: 26, lacks: all},
	}
	if !reflect.DeepEqual(doc.messages, want) {
		t.Errorf("messages = %+v\nwant %+v", doc.messages, want)
	}
}

func TestEnvelopeLacks(t *testing.T) {
	// The documents are YAML in the flow style, each with the payload under
	// the key payload. all declares the three attributes as it should.
	const all = `required: [sequence, factid], properties: {sequence: {type: string}, factid: {type: string}, traceparent: {type: string}}`
	tests := []struct {
		name     string
		document string
		want     []string
	}{
		{
			name:     "an envelope that declares all of them",
			document: `{payload: {` + all + `}}`,
		},
		{
			name: "all through allOf and references inside the document",
			document: `{payload: {allOf: [{$ref: "#/schemas/envelope"}, {properties: {data: {type: object}}}]}, ` +
				`schemas: {envelope: {allOf: [{$ref: "#/schemas/ordered"}, {required: [factid], properties: {factid: {type: string}}}]}, ` +
				`ordered: {required: [sequence], properties: {sequence: {type: string}, traceparent: {type: string}}}}}`,
		},
		{
			name:     "all through an alias",
			document: `{envelope: &envelope {` + all + `}, payload: {allOf: [*envelope]}}`,
		},
		{
			name:     "an attribute that is defined and not required",
			document: `{payload: {required: [factid], properties: {sequence: {}, factid: {}, traceparent: {}}}}`,
			want:     []string{"sequence"},
		},
		{
			name:     "an attribute that is required and not defined",
			document: `{payload: {required: [sequence, factid], properties: {sequence: {}, traceparent: {}}}}`,
			want:     []string{"factid"},
		},
		{
			name:     "no definition of the optional attribute",
			document: `{payload: {required: [sequence, factid], properties: {sequence: {}, factid: {}}}}`,
			want:     []string{"traceparent"},
		},
		{
			name:     "attributes of the data do not count",
			document: `{payload: {properties: {data: {` + all + `}}}}`,
			want:     []string{"sequence", "factid", "traceparent"},
		},
		{
			name:     "attributes of one alternative do not count",
			document: `{payload: {anyOf: [{` + all + `}]}}`,
			want:     []string{"sequence", "factid", "traceparent"},
		},
		{
			name: "a cycle of references, and a reference that names nothing",
			document: `{payload: {$ref: "#/schemas/loop"}, schemas: {loop: {allOf: [{$ref: "#/schemas/loop"}, ` +
				`{$ref: "#/schemas/missing"}, {required: [sequence], properties: {sequence: {}}}]}}}`,
			want: []string{"factid", "traceparent"},
		},
		{
			name:     "a payload that is not a mapping",
			document: `{payload: [sequence, factid]}`,
			want:     []string{"sequence", "factid", "traceparent"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			top, err := parseYAML([]byte(tt.document))
			if err != nil {
				t.Fatal(err)
			}
			if got := envelopeLacks(member(top, "payload"), top); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("envelopeLacks() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadAsyncAPIOfAMissingDocument(t *testing.T) {
	doc, err := loadAsyncAPI(repository(nil), fixtureAsyncAPI)
	if err != nil || !doc.missing {
		t.Errorf("loadAsyncAPI() = %+v, %v; want a missing document", doc, err)
	}
}

func TestLookup(t *testing.T) {
	root, err := parseYAML([]byte(lookupYAML))
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		"/a/1/b/c":     "found",
		"/d/c":         "found",
		"/e~1f~0g":     "found too",
		"/e%7E1f~0g":   "found too",
		"/a/2":         "",
		"/a/x":         "",
		"/a/0/b":       "",
		"no-slash":     "",
		"/%zz":         "",
		"/missing/c":   "",
		"/a/-1/b":      "",
		"/a/1/b/c/d":   "",
		"/e%7e1f%7E0g": "found too",
	}
	for ptr, want := range tests {
		got := ""
		if n := lookup(root, ptr); n != nil {
			got = n.Value
		}
		if got != want {
			t.Errorf("lookup(%q) = %q, want %q", ptr, got, want)
		}
	}
}
