package edges

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/events"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// The files of the fixture: the server of Facility, which is no client; a
// client of Facility in Front Desk; a list of the frontend for Facility, and
// one for Billing that cannot be read; the events of Facility; Cleaning,
// which receives every event of Facility; Display, which receives one; and
// Audit, whose one operation leads to no event.
const (
	facilityServer = "backend/internal/facility/internal/adapter/http/oapi-codegen.yaml"
	frontDeskList  = "backend/internal/front-desk/internal/adapter/facility/oapi-codegen.yaml"
	facilityList   = "frontend/src/lib/api/facility.operations.yaml"
	billingList    = "frontend/src/lib/api/billing.operations.yaml"
	facilityEvents = "contracts/events/facility.asyncapi.yaml"
	cleaningEvents = "contracts/events/cleaning.asyncapi.yaml"
	displayEvents  = "contracts/events/display.asyncapi.yaml"
	auditEvents    = "contracts/events/audit.asyncapi.yaml"
)

// consumer is the AsyncAPI document of a consumer of the channel of
// Facility, with one operation that receives the YAML of messages, or every
// message of the channel without it.
func consumer(messages string) string {
	return "asyncapi: 3.0.0\nchannels:\n  roomEvents:\n    $ref: ./facility.asyncapi.yaml#/channels/roomEvents\n" +
		"operations:\n  receiveRoomEvents:\n    action: receive\n    channel:\n      $ref: \"#/channels/roomEvents\"\n" + messages
}

var fixture = map[string]string{
	facilityServer: "package: http\noutput: api.gen.go\n",
	frontDeskList:  "package: facility\noutput: client.gen.go\noutput-options:\n  include-operation-ids: [listRooms, getRoom]\n",
	facilityList:   "include-operation-ids:\n  - registerRoom\n  - getRoom\n  - getRoom\n",
	billingList:    "include-operation-ids: [\n",
	facilityEvents: "asyncapi: 3.0.0\nchannels:\n  roomEvents:\n    address: /contexts/facility\n    messages:\n" +
		"      roomOpened:\n        name: facility.RoomOpened.v1\n" +
		"      roomCleaned:\n        name: facility.RoomCleaned.v2\n" +
		"      roomCleanedLater:\n        name: facility.RoomCleaned.v10\n" +
		"operations:\n  publishRoomEvents:\n    action: send\n    channel:\n      $ref: \"#/channels/roomEvents\"\n",
	cleaningEvents: consumer(""),
	displayEvents:  consumer("    messages:\n      - $ref: \"#/channels/roomEvents/messages/roomOpened\"\n"),
	auditEvents:    consumer("    messages:\n      - $ref: \"#/channels/roomEvents/messages/roomClosed\"\n"),
}

// fixtureMap is the map of the fixture.
const fixtureMap = header + "\n```mermaid\nflowchart LR\n" +
	"    n_cleaning[\"cleaning\"]\n" +
	"    n_display[\"display\"]\n" +
	"    n_facility[\"facility\"]\n" +
	"    n_front_desk[\"front-desk\"]\n" +
	"    n_web[\"web\"]\n" +
	"    n_front_desk -->|\"2 operations\"| n_facility\n" +
	"    n_web -->|\"2 operations\"| n_facility\n" +
	"    n_facility -.->|\"3 events\"| n_cleaning\n" +
	"    n_facility -.->|\"1 event\"| n_display\n" +
	"```\n" +
	"\n## Calls\n\n" +
	"| Caller | API | Operation |\n|---|---|---|\n" +
	"| front-desk | facility | `getRoom` |\n" +
	"| front-desk | facility | `listRooms` |\n" +
	"| web | facility | `getRoom` |\n" +
	"| web | facility | `registerRoom` |\n" +
	"\n## Events\n\n" +
	"| Publisher | Event | Receiver |\n|---|---|---|\n" +
	"| facility | `facility.RoomCleaned.v2` | cleaning |\n" +
	"| facility | `facility.RoomCleaned.v10` | cleaning |\n" +
	"| facility | `facility.RoomOpened.v1` | cleaning |\n" +
	"| facility | `facility.RoomOpened.v1` | display |\n"

// emptyMap is the map of a repository without edges.
const emptyMap = header +
	"\n## Calls\n\nNo caller lists an operation of an API.\n" +
	"\n## Events\n\nNo context receives an event.\n"

// repository writes the files into a new directory, and opens it.
func repository(t *testing.T, files map[string]string) *os.Root {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		write(t, dir, name, content)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRead(t *testing.T) {
	got, err := Read(repository(t, fixture).FS())
	if err != nil {
		t.Fatal(err)
	}
	cleaned := func(version int) events.Type {
		return events.Type{Context: "facility", Name: "RoomCleaned", Version: version}
	}
	opened := events.Type{Context: "facility", Name: "RoomOpened", Version: 1}
	want := Map{
		Calls: []Call{
			{Caller: "front-desk", API: "facility", Operation: "getRoom"},
			{Caller: "front-desk", API: "facility", Operation: "listRooms"},
			{Caller: "web", API: "facility", Operation: "getRoom"},
			{Caller: "web", API: "facility", Operation: "registerRoom"},
		},
		Receipts: []Receipt{
			{Event: cleaned(2), Receiver: "cleaning"},
			{Event: cleaned(10), Receiver: "cleaning"},
			{Event: opened, Receiver: "cleaning"},
			{Event: opened, Receiver: "display"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Read() = %+v\nwant %+v", got, want)
	}
}

func TestMarkdown(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"the edges of the fixture", fixture, fixtureMap},
		{"no edges", nil, emptyMap},
		{"lists and documents without edges", map[string]string{facilityServer: fixture[facilityServer], billingList: fixture[billingList]}, emptyMap},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := Read(repository(t, tt.files).FS())
			if err != nil {
				t.Fatal(err)
			}
			if got := string(m.Markdown()); got != tt.want {
				t.Errorf("Markdown() =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// A map shows a diagram of the edges of either kind alone.
func TestDiagramOfOneKind(t *testing.T) {
	calls := Map{Calls: []Call{{Caller: "web", API: "facility", Operation: "getRoom"}}}
	receipts := Map{Receipts: []Receipt{{Event: events.Type{Context: "facility", Name: "RoomOpened", Version: 1}, Receiver: "display"}}}
	for _, tt := range []struct {
		m    Map
		want string
	}{
		{calls, "    n_web -->|\"1 operation\"| n_facility\n```\n"},
		{receipts, "    n_facility -.->|\"1 event\"| n_display\n```\n"},
	} {
		if got := string(tt.m.Markdown()); !strings.Contains(got, "flowchart LR\n") || !strings.Contains(got, tt.want) {
			t.Errorf("Markdown() =\n%s\nwant a diagram with\n%s", got, tt.want)
		}
	}
}

func TestGenerateAndStale(t *testing.T) {
	root := repository(t, fixture)
	if got := places(t, root); !reflect.DeepEqual(got, []string{File + ":1: [gen/missing]"}) {
		t.Fatalf("Stale() of no map found %q", got)
	}
	if err := Generate(root); err != nil {
		t.Fatal(err)
	}
	written, err := root.ReadFile(File)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != fixtureMap {
		t.Errorf("Generate() wrote\n%s\nwant\n%s", written, fixtureMap)
	}
	if got := places(t, root); len(got) > 0 {
		t.Fatalf("Stale() of the map that Generate wrote found %q", got)
	}

	// A list of the frontend that changed changes the map first at the line
	// of the calls of web in the diagram.
	before, _, found := strings.Cut(fixtureMap, "    n_web -->")
	if !found {
		t.Fatal("the map of the fixture has no line of the calls of web")
	}
	line := strings.Count(before, "\n") + 1
	if err := root.WriteFile(facilityList, []byte("include-operation-ids: [getRoom]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := []string{File + ":" + strconv.Itoa(line) + ": [gen/stale]"}
	if got := places(t, root); !reflect.DeepEqual(got, want) {
		t.Errorf("Stale() of a map whose list changed found %q, want %q", got, want)
	}
	if err := Generate(root); err != nil {
		t.Fatal(err)
	}
	if got := places(t, root); len(got) > 0 {
		t.Errorf("Stale() after Generate() found %q", got)
	}
}

func TestStaleFindsTheLine(t *testing.T) {
	lines := strings.SplitAfter(emptyMap, "\n")
	tests := []struct {
		name    string
		content string
		line    int
	}{
		{"a line edited by hand", strings.Replace(emptyMap, "No caller", "Nobody", 1), slices.Index(lines, "No caller lists an operation of an API.\n") + 1},
		{"a line added at the end", emptyMap + "| web | facility | `getRoom` |\n", len(lines)},
		{"lines missing at the end", strings.Join(lines[:3], ""), 3},
		{"a last line without its end", strings.TrimSuffix(emptyMap, "\n"), len(lines) - 1},
		{"an empty file", "", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := repository(t, map[string]string{File: tt.content})
			want := []string{File + ":" + strconv.Itoa(tt.line) + ": [gen/stale]"}
			if got := places(t, root); !reflect.DeepEqual(got, want) {
				t.Errorf("Stale() found %q, want %q", got, want)
			}
		})
	}
}

// Read fails on a directory where a list should be a file; so do Generate
// and Stale.
func TestUnreadableRepository(t *testing.T) {
	broken := repository(t, map[string]string{facilityList + "/file": ""})
	if _, err := Read(broken.FS()); err == nil {
		t.Error("Read() of a list that is a directory returned no error")
	}
	if err := Generate(broken); err == nil {
		t.Error("Generate() of a list that is a directory returned no error")
	}
	if _, err := Stale(broken.FS()); err == nil {
		t.Error("Stale() of a list that is a directory returned no error")
	}
	brokenEvents := repository(t, map[string]string{"contracts/events": ""})
	if _, err := Read(brokenEvents.FS()); err == nil {
		t.Error("Read() of a file contracts/events returned no error")
	}
	unreadableMap := repository(t, map[string]string{File + "/file": ""})
	if _, err := Stale(unreadableMap.FS()); err == nil {
		t.Error("Stale() of a map that is a directory returned no error")
	}
	if err := Generate(unreadableMap); err == nil {
		t.Error("Generate() over a map that is a directory returned no error")
	}
	blockedDir := repository(t, map[string]string{"docs/generated": ""})
	if err := Generate(blockedDir); err == nil {
		t.Error("Generate() under a file docs/generated returned no error")
	}
}

// make init writes the map of a repository without the samples from its
// starter file, which must be the map without edges. A repository that init
// initialized has no starter files.
func TestTheStarterOfInitIsTheMapWithoutEdges(t *testing.T) {
	starter, err := os.ReadFile("../../init/starter/" + File + ".starter")
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("init removed the starter files")
	}
	if err != nil {
		t.Fatal(err)
	}
	if string(starter) != emptyMap {
		t.Errorf("the starter of %s is\n%s\nwant the map without edges\n%s", File, starter, emptyMap)
	}
}

// places returns where each finding of Stale is, with its rule.
func places(t *testing.T, root *os.Root) []string {
	t.Helper()
	findings, err := Stale(root.FS())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range findings {
		got = append(got, at(f))
	}
	return got
}

func at(f finding.Finding) string {
	return f.Path + ":" + strconv.Itoa(f.Line) + ": [" + f.Rule + "]"
}
