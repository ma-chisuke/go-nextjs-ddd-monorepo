package events

import (
	_ "embed" // The YAML fixtures are files in testdata.
	"reflect"
	"slices"
	"strings"
	"testing"
)

// publisherAsyncAPI is the document of Facility, which publishes two events
// on its channel roomEvents. consumerAsyncAPI is that of Cleaning, which
// receives both, each through a reference to its own channel, which is a
// reference to that of Facility. Its operations are on lines 6 and 12.
//
//go:embed testdata/publisher.asyncapi.yaml
var publisherAsyncAPI string

//go:embed testdata/consumer.asyncapi.yaml
var consumerAsyncAPI string

const consumerPath = "contracts/events/cleaning.asyncapi.yaml"

// documents returns the files of the publisher and of the consumer.
func documents(publisher, consumer string) map[string]string {
	return map[string]string{fixtureAsyncAPI: publisher, consumerPath: consumer}
}

func TestSubscriptions(t *testing.T) {
	both := Subscription{
		Context:  "cleaning",
		Document: consumerPath,
		Sources:  []string{"/contexts/facility"},
		Types:    []string{"facility.RoomCleaned.v2", "facility.RoomOpened.v1"},
	}
	const second = "contracts/events/booking.asyncapi.yaml"
	tests := []struct {
		name  string
		files map[string]string
		want  []Subscription
	}{
		{
			name:  "what each operation receives, in order",
			files: documents(publisherAsyncAPI, consumerAsyncAPI),
			want:  []Subscription{both},
		},
		{
			name: "an operation without messages receives every message of its channel",
			files: documents(publisherAsyncAPI, edit(t, consumerAsyncAPI,
				"    messages:\n      - $ref: \"#/channels/roomEvents/messages/roomCleaned\"\n", "")),
			want: []Subscription{both},
		},
		{
			name: "two publishers, and two consumers",
			files: map[string]string{
				fixtureAsyncAPI: publisherAsyncAPI,
				second: strings.ReplaceAll(publisherAsyncAPI, "facility", "booking") +
					// A context can publish and consume.
					"  # none\n",
				consumerPath: edit(t, edit(t, consumerAsyncAPI, "operations:\n",
					"  bookingEvents:\n    $ref: ./booking.asyncapi.yaml#/channels/roomEvents\noperations:\n"),
					"  receiveRoomOpened:\n    action: receive\n    channel:\n      $ref: \"#/channels/roomEvents\"\n"+
						"    messages:\n      - $ref: \"#/channels/roomEvents/messages/roomOpened\"",
					"  receiveRoomOpened:\n    action: receive\n    channel:\n      $ref: \"#/channels/bookingEvents\"\n"+
						"    messages:\n      - $ref: \"#/channels/bookingEvents/messages/roomOpened\""),
				"contracts/events/display.asyncapi.yaml": consumerAsyncAPI,
			},
			want: []Subscription{
				{
					Context: "cleaning", Document: consumerPath,
					Sources: []string{"/contexts/booking", "/contexts/facility"},
					Types:   []string{"booking.RoomOpened.v1", "facility.RoomCleaned.v2"},
				},
				{
					Context: "display", Document: "contracts/events/display.asyncapi.yaml",
					Sources: both.Sources, Types: both.Types,
				},
			},
		},
		{
			name:  "a document that only publishes",
			files: map[string]string{fixtureAsyncAPI: publisherAsyncAPI},
		},
		{
			name:  "a document without operations",
			files: map[string]string{fixtureAsyncAPI: "asyncapi: 3.0.0\n"},
		},
		{
			name:  "no contracts",
			files: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, findings, err := Subscriptions(repository(tt.files))
			if err != nil || len(findings) > 0 {
				t.Fatalf("Subscriptions() = %v%s", err, lines(findings))
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Subscriptions() = %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// An operation that leads to no event of a publisher is a finding at its
// name, and the message says why.
func TestAnOperationThatReceivesNoEvent(t *testing.T) {
	tests := []struct {
		name      string
		publisher string
		consumer  string
		line      string
		why       string
	}{
		{
			name:     "a message that the channel does not have",
			consumer: edit(t, consumerAsyncAPI, "messages/roomOpened", "messages/roomClosed"),
			line:     "12",
			why:      "#/channels/roomEvents/messages/roomClosed in contracts/events/cleaning.asyncapi.yaml names nothing",
		},
		{
			name:     "a channel of a document that does not exist",
			consumer: edit(t, consumerAsyncAPI, "./facility.asyncapi.yaml", "./rooms.asyncapi.yaml"),
			line:     "6",
			why:      "./rooms.asyncapi.yaml#/channels/roomEvents in contracts/events/cleaning.asyncapi.yaml names nothing",
		},
		{
			name:     "a channel on the network",
			consumer: edit(t, consumerAsyncAPI, "./facility.asyncapi.yaml", "https://example.com/facility.asyncapi.yaml"),
			line:     "6",
			why:      "https://example.com/facility.asyncapi.yaml#/channels/roomEvents in",
		},
		{
			name:     "a reference that is no pointer",
			consumer: edit(t, consumerAsyncAPI, "#/channels/roomEvents\n", "#channels\n"),
			line:     "6",
			why:      "#channels in contracts/events/cleaning.asyncapi.yaml names nothing",
		},
		{
			name:     "references that go in a circle",
			consumer: edit(t, consumerAsyncAPI, "./facility.asyncapi.yaml#/channels/roomEvents", "\"#/channels/roomEvents\""),
			line:     "6",
			why:      "its references go in a circle",
		},
		{
			name:     "no channel",
			consumer: edit(t, consumerAsyncAPI, "    channel:\n      $ref: \"#/channels/roomEvents\"\n", ""),
			line:     "6",
			why:      "it names no channel",
		},
		{
			name:      "a channel without an address",
			publisher: edit(t, publisherAsyncAPI, "    address: /contexts/facility\n", ""),
			line:      "6",
			why:       "its channel has no address, which is the source of the events",
		},
		{
			name:      "the address of another context",
			publisher: edit(t, publisherAsyncAPI, "address: /contexts/facility", "address: /contexts/rooms"),
			line:      "6",
			why:       "the address of its channel is /contexts/rooms, and the source of facility.RoomCleaned.v2 is /contexts/facility",
		},
		{
			name:      "a message whose name is no type",
			publisher: edit(t, publisherAsyncAPI, "name: facility.RoomCleaned.v2", "name: RoomCleaned"),
			line:      "6",
			why:       `the name of a message is "RoomCleaned", not the type of an event, <context>.<Name>.v<N>`,
		},
		{
			name: "a channel without a message",
			publisher: "asyncapi: 3.0.0\nchannels:\n  roomEvents:\n    address: /contexts/facility\n" +
				"    messages: {}\n",
			consumer: edit(t, consumerAsyncAPI, "    messages:\n      - $ref: \"#/channels/roomEvents/messages/roomCleaned\"\n", ""),
			line:     "6",
			why:      "its channel has no message",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := documents(cmpOr(tt.publisher, publisherAsyncAPI), cmpOr(tt.consumer, consumerAsyncAPI))
			_, findings, err := Subscriptions(repository(files))
			if err != nil || len(findings) == 0 {
				t.Fatalf("Subscriptions() = %v, %d findings; want one at line %s", err, len(findings), tt.line)
			}
			if at := consumerPath + ":" + tt.line + ": [events/subscription]"; places(findings[:1])[0] != at ||
				!strings.Contains(findings[0].Message, tt.why) {
				t.Errorf("Subscriptions() found%s\nwant %s with %q", lines(findings), at, tt.why)
			}
		})
	}
}

// lint-events reports a broken subscription, and a document that does not
// parse once, however many schemas and consumers lead to it.
func TestLintChecksTheSubscriptions(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name:  "documents that lead to events",
			files: documents(publisherAsyncAPI, consumerAsyncAPI),
		},
		{
			name:  "an operation that leads to none",
			files: documents(publisherAsyncAPI, edit(t, consumerAsyncAPI, "messages/roomOpened", "messages/roomClosed")),
			want:  []string{consumerPath + ":12: [events/subscription]"},
		},
		{
			name: "a publisher that does not parse",
			files: map[string]string{
				fixtureSchema: goodSchema, fixtureAsyncAPI: "asyncapi: [\n", consumerPath: "asyncapi: 3.0.0\n",
			},
			want: []string{fixtureAsyncAPI + ":2: [events/asyncapi]"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var schemas []string
			if _, ok := tt.files[fixtureSchema]; ok {
				schemas = []string{fixtureSchema}
			}
			findings, err := Lint(repository(tt.files), schemas)
			if err != nil {
				t.Fatal(err)
			}
			if got := places(findings); !slices.Equal(got, tt.want) && len(got)+len(tt.want) > 0 {
				t.Errorf("Lint() found %q%s\nwant %q", got, lines(findings), tt.want)
			}
		})
	}
}

func TestParseType(t *testing.T) {
	tests := []struct {
		in     string
		want   Type
		wantOK bool
	}{
		{"facility.RoomCleaned.v2", Type{Context: "facility", Name: "RoomCleaned", Version: 2}, true},
		{"facility.RoomCleaned.v10", Type{Context: "facility", Name: "RoomCleaned", Version: 10}, true},
		{"facility.RoomCleaned", Type{}, false},
		{"facility.roomCleaned.v1", Type{}, false},
		{"facility.RoomCleaned.v0", Type{}, false},
		{"facility.RoomCleaned.v99999999999999999999", Type{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := ParseType(tt.in)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("ParseType(%q) = %+v, %t; want %+v, %t", tt.in, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
