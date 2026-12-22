package http_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/event"
	facilityhttp "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/http"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres/postgrestest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem"
)

var registeredAt = time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)

// clock is the time of the use cases of a test, which the test moves.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

// Now returns the time that the test set last.
func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set moves the clock to now.
func (c *clock) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// staffID is the id of the person of the staff in whose name the clients of
// the tests call: only staff registers a room.
const staffID = "apitest-staff"

// newClient returns a client of the Facility API over an empty in-memory
// store, in the name of a person of the staff. Every response it receives is
// checked against the API document.
func newClient(t *testing.T) *apitest.Client {
	t.Helper()
	return newClientOver(t, &postgrestest.Fake{})
}

// useCases hands the operations the use cases of rooms as they are: the API
// tests read the answers, and the tests of module.go the lines of the use
// cases.
func useCases(rooms *app.Rooms) facilityhttp.UseCases {
	return facilityhttp.UseCases{
		RegisterRoom: rooms.RegisterRoom, GetRoom: rooms.GetRoom, ListRooms: rooms.ListRooms, RetireRoom: rooms.RetireRoom,
	}
}

// newClientOver returns a client of the Facility API over fake, in the name
// of a person of the staff, at the moment registeredAt.
func newClientOver(t *testing.T, fake *postgrestest.Fake) *apitest.Client {
	t.Helper()
	return newClientAt(t, fake, &clock{now: registeredAt})
}

// newClientAt returns a client of the Facility API over fake, in the name of
// a person of the staff, whose use cases read the time from the clock.
func newClientAt(t *testing.T, fake *postgrestest.Fake, clock *clock) *apitest.Client {
	t.Helper()
	rooms := app.NewRooms(fake, event.NewMapping(), clock.Now)
	handler, err := facilityhttp.NewHandler(useCases(rooms), apitest.PublicKeys(t), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := facilityhttp.Document()
	if err != nil {
		t.Fatal(err)
	}
	return apitest.New(t, doc, handler, "facility").As(staffID, "staff")
}

func newRoom(name string) map[string]any {
	return map[string]any{
		"name":      name,
		"capacity":  8,
		"openFrom":  "09:00",
		"openUntil": "18:00",
		"timeZone":  "Asia/Tokyo",
	}
}

// wantProblem checks that res is the problem of the given kind.
func wantProblem(t *testing.T, res apitest.Response, slug string, status int) problem.Problem {
	t.Helper()
	var p problem.Problem
	res.JSON(t, &p)
	if res.Status != status || !strings.HasSuffix(p.Type, "/"+slug+".md") {
		t.Errorf("got status %d and type %q, want status %d and the problem %q\n%s", res.Status, p.Type, status, slug, res.Body)
	}
	if got := res.Header.Get("Content-Type"); got != problem.MediaType {
		t.Errorf("got the content type %q, want %q", got, problem.MediaType)
	}
	return p
}

func TestRegisterAndGetRoom(t *testing.T) {
	t.Parallel()
	client := newClient(t)

	res := client.Do(http.MethodPost, "/rooms", newRoom("Aoba"))
	if res.Status != http.StatusCreated {
		t.Fatalf("got status %d, want 201\n%s", res.Status, res.Body)
	}
	var created facilityhttp.Room
	res.JSON(t, &created)
	if created.Name != "Aoba" || created.Capacity != 8 || created.OpenFrom != "09:00" || created.OpenUntil != "18:00" || created.TimeZone != "Asia/Tokyo" {
		t.Errorf("the registered room is not the one that was sent: %+v", created)
	}
	if !created.CreatedAt.Equal(registeredAt) {
		t.Errorf("got createdAt %s, want %s", created.CreatedAt, registeredAt)
	}
	location := res.Header.Get("Location")
	if location != "/rooms/"+created.Id.String() {
		t.Errorf("got Location %q, want the URL of the new room", location)
	}

	res = client.Do(http.MethodGet, location, nil)
	if res.Status != http.StatusOK {
		t.Fatalf("got status %d, want 200\n%s", res.Status, res.Body)
	}
	var got facilityhttp.Room
	res.JSON(t, &got)
	if got != created {
		t.Errorf("got %+v, want the registered room %+v", got, created)
	}
}

func TestRegisterRoomRejections(t *testing.T) {
	t.Parallel()
	with := func(key string, value any) map[string]any {
		room := newRoom("Aoba")
		room[key] = value
		return room
	}
	without := func(key string) map[string]any {
		room := newRoom("Aoba")
		delete(room, key)
		return room
	}
	tests := []struct {
		name    string
		body    any
		slug    string
		status  int
		pointer string
	}{
		{"the JSON is broken", []byte(`{"name":`), "malformed-request", http.StatusBadRequest, ""},
		{"capacity is zero", with("capacity", 0), "validation-error", http.StatusUnprocessableEntity, "/capacity"},
		{"capacity is over the limit", with("capacity", 1001), "validation-error", http.StatusUnprocessableEntity, "/capacity"},
		{"name is empty", with("name", ""), "validation-error", http.StatusUnprocessableEntity, "/name"},
		{"name is missing", without("name"), "validation-error", http.StatusUnprocessableEntity, "/name"},
		// PostgreSQL stores no U+0000 in text, so the document refuses it
		// before the store fails with 500.
		{"name holds U+0000", with("name", "Aoba\x00"), "validation-error", http.StatusUnprocessableEntity, "/name"},
		{"openFrom is not a time of day", with("openFrom", "9am"), "validation-error", http.StatusUnprocessableEntity, "/openFrom"},
		// The error points at the object that holds the unknown property.
		{"a property is unknown", with("floor", 3), "validation-error", http.StatusUnprocessableEntity, ""},
		{"the room closes before it opens", with("openUntil", "08:00"), "invalid-opening-hours", http.StatusUnprocessableEntity, ""},
		{"the room opens and closes at the same time", with("openUntil", "09:00"), "invalid-opening-hours", http.StatusUnprocessableEntity, ""},
		{"the time zone does not exist", with("timeZone", "Mars/Olympus"), "unknown-time-zone", http.StatusUnprocessableEntity, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res := newClient(t).Do(http.MethodPost, "/rooms", tt.body)
			p := wantProblem(t, res, tt.slug, tt.status)
			if tt.pointer == "" {
				return
			}
			for _, invalid := range p.Errors {
				if invalid.Pointer == tt.pointer {
					return
				}
			}
			t.Errorf("no error points at %q: %+v", tt.pointer, p.Errors)
		})
	}
}

// JSON Schema counts 8.0 as an integer, so the document allows it for the
// capacity, and the API takes it as 8.
func TestRegisterRoomWithAWholeNumberWrittenWithAFraction(t *testing.T) {
	t.Parallel()
	body := `{"name":"Aoba","capacity":8.0,"openFrom":"09:00","openUntil":"18:00","timeZone":"Asia/Tokyo"}`
	res := newClient(t).Do(http.MethodPost, "/rooms", []byte(body))
	if res.Status != http.StatusCreated {
		t.Fatalf("got status %d, want 201\n%s", res.Status, res.Body)
	}
	var created facilityhttp.Room
	res.JSON(t, &created)
	if created.Capacity != 8 {
		t.Errorf("got capacity %d, want 8", created.Capacity)
	}
}

func TestRegisterRoomWithAnotherMediaType(t *testing.T) {
	t.Parallel()
	res := newClient(t).Do(http.MethodPost, "/rooms", []byte("name=Aoba"), apitest.Header("Content-Type", "text/plain"))
	wantProblem(t, res, "unsupported-media-type", http.StatusUnsupportedMediaType)
}

func TestRegisterRoomWithATakenName(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	client.Do(http.MethodPost, "/rooms", newRoom("Aoba"))
	res := client.Do(http.MethodPost, "/rooms", newRoom("Aoba"))
	wantProblem(t, res, "room-name-taken", http.StatusConflict)
}

// A conflict that outlasts every try of the transaction is answered with
// 409, which tells the client to send the request again (TPL-0032).
func TestRegisterRoomAfterTooManyConflicts(t *testing.T) {
	t.Parallel()
	res := newClientOver(t, &postgrestest.Fake{TooManyConflicts: true}).Do(http.MethodPost, "/rooms", newRoom("Aoba"))
	wantProblem(t, res, "too-many-conflicts", http.StatusConflict)
}

func TestGetRoomRejections(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	wantProblem(t, client.Do(http.MethodGet, "/rooms/0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a", nil), "room-not-found", http.StatusNotFound)
	wantProblem(t, client.Do(http.MethodGet, "/rooms/not-a-uuid", nil), "validation-error", http.StatusUnprocessableEntity)
}

func TestListRoomsInPages(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	for _, name := range []string{"Cedar", "Aoba", "Birch"} {
		client.Do(http.MethodPost, "/rooms", newRoom(name))
	}

	var names []string
	target := "/rooms?limit=2"
	for pages := 0; ; pages++ {
		if pages > 2 {
			t.Fatal("the listing does not end")
		}
		res := client.Do(http.MethodGet, target, nil)
		if res.Status != http.StatusOK {
			t.Fatalf("got status %d, want 200\n%s", res.Status, res.Body)
		}
		var page facilityhttp.RoomPage
		res.JSON(t, &page)
		if len(page.Items) > 2 {
			t.Errorf("a page holds %d rooms, and the limit is 2", len(page.Items))
		}
		for _, room := range page.Items {
			names = append(names, room.Name)
		}
		if page.NextCursor == nil {
			break
		}
		target = "/rooms?limit=2&cursor=" + *page.NextCursor
	}
	if got, want := strings.Join(names, ","), "Aoba,Birch,Cedar"; got != want {
		t.Errorf("got the rooms %s, want %s, each once and in the order of their names", got, want)
	}
}

func TestListRoomsRejections(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	wantProblem(t, client.Do(http.MethodGet, "/rooms?limit=0", nil), "validation-error", http.StatusUnprocessableEntity)
	wantProblem(t, client.Do(http.MethodGet, "/rooms?limit=101", nil), "validation-error", http.StatusUnprocessableEntity)
	wantProblem(t, client.Do(http.MethodGet, "/rooms?cursor=not-a-cursor", nil), "invalid-cursor", http.StatusUnprocessableEntity)
}

// register registers a room of the name, and returns it.
func register(t *testing.T, client *apitest.Client, name string) facilityhttp.Room {
	t.Helper()
	res := client.Do(http.MethodPost, "/rooms", newRoom(name))
	if res.Status != http.StatusCreated {
		t.Fatalf("got status %d for the registration of %s, want 201\n%s", res.Status, name, res.Body)
	}
	var room facilityhttp.Room
	res.JSON(t, &room)
	if room.RetiredAt != nil {
		t.Errorf("a new room is retired at %s, want null", room.RetiredAt)
	}
	return room
}

// listedNames returns the names of the rooms that the first page lists.
func listedNames(t *testing.T, client *apitest.Client) string {
	t.Helper()
	res := client.Do(http.MethodGet, "/rooms", nil)
	if res.Status != http.StatusOK {
		t.Fatalf("got status %d, want 200\n%s", res.Status, res.Body)
	}
	var page facilityhttp.RoomPage
	res.JSON(t, &page)
	names := make([]string, 0, len(page.Items))
	for _, room := range page.Items {
		names = append(names, room.Name)
	}
	return strings.Join(names, ",")
}

// wantRetired checks that res is the room, retired at at, and otherwise as
// it was registered.
func wantRetired(t *testing.T, what string, res apitest.Response, registered facilityhttp.Room, at time.Time) {
	t.Helper()
	if res.Status != http.StatusOK {
		t.Fatalf("%s: got status %d, want 200\n%s", what, res.Status, res.Body)
	}
	var got facilityhttp.Room
	res.JSON(t, &got)
	if got.RetiredAt == nil || !got.RetiredAt.Equal(at) {
		t.Errorf("%s: got retiredAt %v, want %s", what, got.RetiredAt, at)
	}
	got.RetiredAt = nil
	if got != registered {
		t.Errorf("%s: got %+v, want the registered room %+v", what, got, registered)
	}
}

// wantEvents checks that the outbox of fake holds the event of the
// retirement of each room, in order, and nothing else.
func wantEvents(t *testing.T, fake *postgrestest.Fake, retired ...facilityhttp.Room) {
	t.Helper()
	stored := fake.Outbox()
	if len(stored) != len(retired) {
		t.Fatalf("the outbox holds %d events, want %d, one for each retired room", len(stored), len(retired))
	}
	for i, room := range retired {
		e, err := platformevent.Parse(stored[i].Payload)
		if err != nil {
			t.Fatal(err)
		}
		eventtest.AssertMatchesContract(t, e)
		want := fmt.Sprintf(`{"roomId":%q,"retiredAt":%q}`, room.Id, room.RetiredAt.Format(time.RFC3339Nano))
		if e.Type != "facility.RoomRetired.v1" || e.Subject != room.Id.String() || stored[i].Subject != e.Subject ||
			e.Sequence != "0000000000000000002" || stored[i].Sequence != 2 || string(e.Data) != want {
			t.Errorf("the outbox holds %+v with the data %s, want facility.RoomRetired.v1 about %s at version 2, with %s",
				e, e.Data, room.Id, want)
		}
	}
}

// A retired room leaves the list and stays readable, with the moment of its
// retirement; it is retired once, and keeps its name. The retirement writes
// its event, and a second one writes none.
func TestRetireRoom(t *testing.T) {
	t.Parallel()
	now := &clock{now: registeredAt}
	fake := &postgrestest.Fake{}
	client := newClientAt(t, fake, now)
	aoba := register(t, client, "Aoba")
	register(t, client, "Birch")
	target := "/rooms/" + aoba.Id.String() + "/retirement"

	if got := fake.Outbox(); len(got) != 0 {
		t.Fatalf("the registrations wrote the events %+v, want none", got)
	}
	retiredAt := registeredAt.Add(48 * time.Hour)
	now.Set(retiredAt)
	res := client.Do(http.MethodPost, target, nil)
	wantRetired(t, "the retirement", res, aoba, retiredAt)
	var retired facilityhttp.Room
	res.JSON(t, &retired)
	wantEvents(t, fake, retired)
	wantRetired(t, "the retired room", client.Do(http.MethodGet, "/rooms/"+aoba.Id.String(), nil), aoba, retiredAt)
	if got, want := listedNames(t, client), "Birch"; got != want {
		t.Errorf("the list holds %s, want %s: a retired room is in no page", got, want)
	}

	// A room is retired once, and keeps the moment of its first retirement.
	now.Set(retiredAt.Add(time.Hour))
	p := wantProblem(t, client.Do(http.MethodPost, target, nil), "room-retired", http.StatusConflict)
	if !strings.Contains(p.Detail, retiredAt.Format(time.RFC3339)) {
		t.Errorf("got the detail %q, want the moment of the retirement", p.Detail)
	}
	wantRetired(t, "the room after a second retirement", client.Do(http.MethodGet, "/rooms/"+aoba.Id.String(), nil), aoba, retiredAt)
	wantEvents(t, fake, retired)

	// The retired room keeps its name: no new room takes it.
	wantProblem(t, client.Do(http.MethodPost, "/rooms", newRoom("Aoba")), "room-name-taken", http.StatusConflict)
	if got, want := listedNames(t, client), "Birch"; got != want {
		t.Errorf("the list holds %s, want %s", got, want)
	}
}

func TestRetireRoomRejections(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	wantProblem(t, client.Do(http.MethodPost, "/rooms/0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a/retirement", nil),
		"room-not-found", http.StatusNotFound)
	wantProblem(t, client.Do(http.MethodPost, "/rooms/not-a-uuid/retirement", nil), "validation-error", http.StatusUnprocessableEntity)
}

// The retirement and its event are kept together or not at all: when the
// outbox refuses the event, the API answers 500, and the room stays in use.
func TestRetireRoomWhoseEventIsRefused(t *testing.T) {
	t.Parallel()
	fake := &postgrestest.Fake{}
	client := newClientOver(t, fake)
	aoba := register(t, client, "Aoba")
	fake.RefuseEvents = true
	wantProblem(t, client.Do(http.MethodPost, "/rooms/"+aoba.Id.String()+"/retirement", nil), "internal-error", http.StatusInternalServerError)
	res := client.Do(http.MethodGet, "/rooms/"+aoba.Id.String(), nil)
	var got facilityhttp.Room
	res.JSON(t, &got)
	if res.Status != http.StatusOK || got.RetiredAt != nil {
		t.Errorf("got status %d and the room %+v, want the room in use", res.Status, got)
	}
	if names := listedNames(t, client); names != "Aoba" {
		t.Errorf("the list holds %q, want Aoba", names)
	}
}

func TestRetireRoomAfterTooManyConflicts(t *testing.T) {
	t.Parallel()
	res := newClientOver(t, &postgrestest.Fake{TooManyConflicts: true}).
		Do(http.MethodPost, "/rooms/0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a/retirement", nil)
	wantProblem(t, res, "too-many-conflicts", http.StatusConflict)
}

func TestRequestsOutsideTheDocument(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	wantProblem(t, client.Do(http.MethodGet, "/room-booking", nil), "not-found", http.StatusNotFound)
	tests := []struct{ method, path, allow string }{
		{http.MethodDelete, "/rooms", "GET, POST"},
		{http.MethodDelete, "/rooms/0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a/retirement", "POST"},
	}
	for _, tt := range tests {
		res := client.Do(tt.method, tt.path, nil)
		wantProblem(t, res, "method-not-allowed", http.StatusMethodNotAllowed)
		if got := res.Header.Get("Allow"); got != tt.allow {
			t.Errorf("%s %s: got Allow %q, want %q", tt.method, tt.path, got, tt.allow)
		}
	}
}

// operation is a request of each operation of the API.
type operation struct {
	method, path string
	body         any
}

// everyOperation holds a request of each operation of the API.
func everyOperation() []operation {
	return []operation{
		{http.MethodPost, "/rooms", newRoom("Aoba")},
		{http.MethodGet, "/rooms", nil},
		{http.MethodGet, "/rooms/0193a6f0-7b5c-7e2a-9c3d-000000000001", nil},
		{http.MethodPost, "/rooms/0193a6f0-7b5c-7e2a-9c3d-000000000001/retirement", nil},
	}
}

// wantUnauthenticated sends each operation with the option, and checks that
// the API answers 401 with the problem unauthenticated.
func wantUnauthenticated(t *testing.T, client *apitest.Client, name string, option apitest.Option) {
	t.Helper()
	for _, op := range everyOperation() {
		res := client.Do(op.method, op.path, op.body, option)
		wantProblem(t, res, "unauthenticated", http.StatusUnauthorized)
		if got := res.Header.Get("WWW-Authenticate"); got != "Bearer" {
			t.Errorf("%s %s %s: got WWW-Authenticate %q, want Bearer", op.method, op.path, name, got)
		}
	}
}

// TestEveryOperationNeedsAToken sends each operation without a token, and
// with a token for another API; platform/httpserver tests each other reason
// why a token is not valid.
func TestEveryOperationNeedsAToken(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	forReservation, err := apitest.Signer(t, apitoken.Web).Person("reservation", apitest.PersonID, apitest.Email(apitest.PersonID), nil, apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	wantUnauthenticated(t, client, "without a token", apitest.WithoutToken())
	wantUnauthenticated(t, client, "with a token for another API", apitest.Bearer(forReservation))
}

// The API trusts the callers that x-callers of its document names, web and
// reservation, and no other issuer (TPL-0033). A token of the process of
// notification, with a key pair of its own, gets 401 on every operation,
// though it is valid in every other respect.
func TestACallerThatTheDocumentDoesNotNameGets401(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	token, err := apitest.Signer(t, "notification").Process("facility", apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	if caller, err := apitest.Verifier(t, "facility", "notification").Verify(token); err != nil || caller.ID != "notification" {
		t.Fatalf("the token is not valid for an API that trusts notification: %+v, %v", caller, err)
	}
	wantUnauthenticated(t, client, "with a token of notification", apitest.Bearer(token))
}

// Only staff registers a room (TPL-0030). The API refuses anyone else with
// the problem forbidden, which names the role and repeats nothing of the
// caller, and registers nothing; everyone with a token reads the rooms.
func TestOnlyStaffRegistersARoom(t *testing.T) {
	t.Parallel()
	staff := newClient(t)
	process, err := apitest.Signer(t, "reservation").Process("facility", apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	others := []struct {
		name    string
		client  *apitest.Client
		options []apitest.Option
	}{
		{"a person without a role", staff.As(apitest.PersonID), nil},
		{"a person with another role", staff.As("apitest-auditor", "auditor"), nil},
		{"the process of Reservation", staff, []apitest.Option{apitest.Bearer(process)}},
	}
	for _, other := range others {
		res := other.client.Do(http.MethodPost, "/rooms", newRoom("Aoba"), other.options...)
		p := wantProblem(t, res, "forbidden", http.StatusForbidden)
		if p.Detail != "Registering a room needs the role staff." {
			t.Errorf("%s: got the detail %q, want the role that the operation needs", other.name, p.Detail)
		}
		for _, secret := range []string{"auditor", apitest.PersonID, "reservation"} {
			if strings.Contains(string(res.Body), secret) {
				t.Errorf("%s: the problem repeats %q of the caller: %s", other.name, secret, res.Body)
			}
		}
	}

	// The name is still free: nothing was registered.
	res := staff.Do(http.MethodPost, "/rooms", newRoom("Aoba"))
	if res.Status != http.StatusCreated {
		t.Fatalf("staff: got status %d, want 201\n%s", res.Status, res.Body)
	}
	location := res.Header.Get("Location")
	for _, other := range others {
		if res := other.client.Do(http.MethodGet, location, nil, other.options...); res.Status != http.StatusOK {
			t.Errorf("%s reads the room: got status %d, want 200\n%s", other.name, res.Status, res.Body)
		}
		if res := other.client.Do(http.MethodGet, "/rooms", nil, other.options...); res.Status != http.StatusOK {
			t.Errorf("%s lists the rooms: got status %d, want 200\n%s", other.name, res.Status, res.Body)
		}
	}
}

// Only staff retires a room (TPL-0030). The API refuses anyone else with the
// problem forbidden, which names the role, before it looks at the room: a
// room that does not exist is refused the same way. The room stays in use.
func TestOnlyStaffRetiresARoom(t *testing.T) {
	t.Parallel()
	fake := &postgrestest.Fake{}
	staff := newClientOver(t, fake)
	process, err := apitest.Signer(t, "reservation").Process("facility", apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	others := []struct {
		name    string
		client  *apitest.Client
		options []apitest.Option
	}{
		{"a person without a role", staff.As(apitest.PersonID), nil},
		{"a person with another role", staff.As("apitest-auditor", "auditor"), nil},
		{"the process of Reservation", staff, []apitest.Option{apitest.Bearer(process)}},
	}
	aoba := register(t, staff, "Aoba")
	for _, other := range others {
		for _, room := range []string{aoba.Id.String(), "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a"} {
			res := other.client.Do(http.MethodPost, "/rooms/"+room+"/retirement", nil, other.options...)
			p := wantProblem(t, res, "forbidden", http.StatusForbidden)
			if p.Detail != "Retiring a room needs the role staff." {
				t.Errorf("%s: got the detail %q, want the role that the operation needs", other.name, p.Detail)
			}
		}
	}
	if got := listedNames(t, staff); got != "Aoba" {
		t.Errorf("the list holds %q, want Aoba: no retirement was allowed", got)
	}
	wantEvents(t, fake)
	res := staff.Do(http.MethodPost, "/rooms/"+aoba.Id.String()+"/retirement", nil)
	if res.Status != http.StatusOK {
		t.Fatalf("staff: got status %d, want 200\n%s", res.Status, res.Body)
	}
	var retired facilityhttp.Room
	res.JSON(t, &retired)
	wantEvents(t, fake, retired)
}

// TestReservationReadsARoom reads a room as the process of Reservation does,
// with a token that it signs itself.
func TestReservationReadsARoom(t *testing.T) {
	t.Parallel()
	client := newClient(t)
	res := client.Do(http.MethodPost, "/rooms", newRoom("Aoba"))
	if res.Status != http.StatusCreated {
		t.Fatalf("got status %d, want 201\n%s", res.Status, res.Body)
	}
	token, err := apitest.Signer(t, "reservation").Process("facility", apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	res = client.Do(http.MethodGet, res.Header.Get("Location"), nil, apitest.Bearer(token))
	if res.Status != http.StatusOK {
		t.Errorf("got status %d, want 200\n%s", res.Status, res.Body)
	}
}

func TestHealthCheck(t *testing.T) {
	t.Parallel()
	rooms := app.NewRooms(&postgrestest.Fake{}, event.NewMapping(), time.Now)
	handler, err := facilityhttp.NewHandler(useCases(rooms), apitest.PublicKeys(t), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	res := apitest.Raw(handler, http.MethodGet, "/healthz")
	if res.Status != http.StatusNoContent {
		t.Errorf("got status %d, want 204", res.Status)
	}
}
