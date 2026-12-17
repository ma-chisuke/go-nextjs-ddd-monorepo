package events

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// cleanedSchema is the schema of facility.RoomCleaned.v2, which
// consumerAsyncAPI receives, and markedSchema the same with a property that
// holds personal data.
const cleanedSchema = "contracts/events/facility/RoomCleaned.v2.json"

func markedSchema(t *testing.T) string {
	t.Helper()
	return edit(t, goodSchema, `"type": "integer",`, `"type": "integer", "x-personal-data": true,`)
}

// declaring returns the document of Cleaning with the value as its
// retention, on line 2.
func declaring(t *testing.T, value string) string {
	t.Helper()
	return edit(t, consumerAsyncAPI, "asyncapi: 3.0.0\n", "asyncapi: 3.0.0\nx-personal-data-retention-days: "+value+"\n")
}

// A context that receives personal data says for how many days it keeps it,
// and lint-events and the generator agree about which context does not.
func TestAConsumerOfPersonalDataDeclaresItsRetention(t *testing.T) {
	const missing, wrong = consumerPath + ":1: [events/retention]", consumerPath + ":2: [events/retention]"
	shared := "contracts/events/facility/Cleaner.json"
	tests := []struct {
		name string
		// consumer replaces consumerAsyncAPI.
		consumer string
		// schemas holds the event schemas, by path.
		schemas map[string]string
		want    []string
	}{
		{
			name:    "no personal data, and no retention",
			schemas: map[string]string{cleanedSchema: goodSchema},
		},
		{
			name:    "personal data, and no retention",
			schemas: map[string]string{cleanedSchema: markedSchema(t)},
			want:    []string{missing},
		},
		{
			name: "personal data in two events is one finding",
			schemas: map[string]string{
				cleanedSchema: markedSchema(t), "contracts/events/facility/RoomOpened.v1.json": markedSchema(t),
			},
			want: []string{missing},
		},
		{
			name: "personal data inside a property",
			schemas: map[string]string{cleanedSchema: edit(t, goodSchema, `"minimum": 0`,
				`"minimum": 0, "items": {"properties": {"cleaner": {"x-personal-data": true}}}`)},
			want: []string{missing},
		},
		{
			name: "personal data in a definition of an earlier draft",
			schemas: map[string]string{cleanedSchema: edit(t, edit(t, goodSchema, `"minimum": 0`, `"$ref": "#/definitions/floor"`),
				`"type": "object",`, `"type": "object", "definitions": {"floor": {"x-personal-data": true}},`)},
			want: []string{missing},
		},
		{
			name: "personal data in a file that the schema refers to",
			schemas: map[string]string{
				cleanedSchema: edit(t, goodSchema, `"minimum": 0`, `"$ref": "Cleaner.json#/$defs/name"`),
				// The file refers back, which must not go on for ever.
				shared: `{"$defs": {"name": {"x-personal-data": true}, "room": {"$ref": "RoomCleaned.v2.json"}}}`,
			},
			want: []string{missing},
		},
		{
			name:    "an event that the context does not receive",
			schemas: map[string]string{fixtureSchema: markedSchema(t)},
		},
		{
			name:    "a schema that does not parse",
			schemas: map[string]string{cleanedSchema: "{"},
		},
		{
			name:     "a retention",
			consumer: declaring(t, "14"),
			schemas:  map[string]string{cleanedSchema: markedSchema(t)},
		},
		{
			name:     "a retention longer than a queue can keep a message",
			consumer: declaring(t, "400"),
			schemas:  map[string]string{cleanedSchema: markedSchema(t)},
		},
		{
			name:     "one day",
			consumer: declaring(t, "1"),
			schemas:  map[string]string{cleanedSchema: markedSchema(t)},
		},
		{name: "no day", consumer: declaring(t, "0"), want: []string{wrong}},
		{name: "a text", consumer: declaring(t, `"14"`), want: []string{wrong}},
		{name: "a part of a day", consumer: declaring(t, "1.5"), want: []string{wrong}},
		{name: "a number with its unit", consumer: declaring(t, "14 days"), want: []string{wrong}},
		{name: "a list", consumer: declaring(t, "[14]"), want: []string{wrong}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := documents(publisherAsyncAPI, cmpOr(tt.consumer, consumerAsyncAPI))
			for p, schema := range tt.schemas {
				files[p] = schema
			}
			linted, err := Lint(repository(files), nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := places(linted); !slices.Equal(got, tt.want) && len(got)+len(tt.want) > 0 {
				t.Errorf("Lint() found %q%s\nwant %q", got, lines(linted), tt.want)
			}
			generated, err := Generate(checkout(t, files))
			if err != nil {
				t.Fatal(err)
			}
			if got := places(generated); !slices.Equal(got, tt.want) && len(got)+len(tt.want) > 0 {
				t.Errorf("Generate() found %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTheMessageNamesThePersonalData(t *testing.T) {
	files := documents(publisherAsyncAPI, consumerAsyncAPI)
	files[cleanedSchema] = markedSchema(t)
	findings, err := Lint(repository(files), nil)
	if err != nil {
		t.Fatal(err)
	}
	const want = consumerPath + ":1: [events/retention] the context receives facility.RoomCleaned.v2, which holds personal data at " +
		"/properties/floor of " + cleanedSchema + ", and the document does not say how long the context keeps it. " +
		"Fix: decide for how many days the context keeps that data, in its queues and in its tables, " +
		"and write the number at the top of the document, such as x-personal-data-retention-days: 14. See TPL-0031."
	if len(findings) != 1 || findings[0].String() != want {
		t.Errorf("Lint() found%s\nwant\n\t%s", lines(findings), want)
	}
}

// The number reaches the infrastructure and the code of the context.
func TestGenerateWritesTheRetention(t *testing.T) {
	root := checkout(t, documents(publisherAsyncAPI, declaring(t, "30")))
	if findings, err := Generate(root); err != nil || len(findings) > 0 {
		t.Fatalf("Generate() = %v%s", err, lines(findings))
	}
	subscription, err := root.ReadFile(cleaningSubscription)
	if err != nil {
		t.Fatal(err)
	}
	var read struct {
		RetentionDays int `json:"retention_days"`
	}
	if err := json.Unmarshal(subscription, &read); err != nil || read.RetentionDays != 30 {
		t.Errorf("%s holds the retention %d (%v), want 30:\n%s", cleaningSubscription, read.RetentionDays, err, subscription)
	}
	want := strings.Replace(wantTypes, "package event\n", `package event

import "time"

// PersonalDataRetention is how long the context keeps the personal data of
// the events that it receives, as its AsyncAPI document declares. Its queues
// follow the same number, and what it stores goes after that time (TPL-0031).
const PersonalDataRetention = 30 * 24 * time.Hour
`, 1)
	if got, err := root.ReadFile(cleaningTypes); err != nil || string(got) != want {
		t.Errorf("%s holds\n%s(%v)\nwant\n%s", cleaningTypes, got, err, want)
	}
}

// A mark says yes or is not there, so that nobody reads false as a decision
// about a value that has a mark elsewhere.
func TestTheMarkOfPersonalDataIsTrue(t *testing.T) {
	for value, want := range map[string][]string{
		"true":             nil,
		"false":            {fixtureSchema + ":15: [events/personal-data]"},
		`"yes"`:            {fixtureSchema + ":15: [events/personal-data]"},
		`{"kind": "name"}`: {fixtureSchema + ":15: [events/personal-data]"},
	} {
		files := map[string]string{
			fixtureAsyncAPI: goodAsyncAPI,
			fixtureSchema:   edit(t, goodSchema, `"type": "integer",`, `"type": "integer", "x-personal-data": `+value+`,`),
		}
		findings, err := Lint(repository(files), []string{fixtureSchema})
		if err != nil {
			t.Fatal(err)
		}
		if got := places(findings); !slices.Equal(got, want) && len(got)+len(want) > 0 {
			t.Errorf("with the mark %s, Lint() found %q%s\nwant %q", value, got, lines(findings), want)
		}
	}
}
