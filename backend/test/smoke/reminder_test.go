//go:build smoke

package smoke

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
)

// repository is the root of the repository, from this package, where the
// test runs `make job`.
const repository = "../../.."

// TestRemindTheOrganizerOfAReservationThatStartsSoon books a reservation
// that starts within the notice of a reminder, and runs the job
// remind-organizers of Reservation with `make job`, which puts on the queue
// of Reservation the message that the schedule of the job holds in AWS
// Emulator (TPL-0036). The consumer of Reservation runs the job: it reminds
// the organizer through the outbox, the relay, the event bus, and the queue
// of Notification, which sends the mail. A second run reminds nobody again.
func TestRemindTheOrganizerOfAReservationThatStartsSoon(t *testing.T) {
	facility := connect(t, "facility", "FACILITY_URL", "http://127.0.0.1:18081")
	reservations := connect(t, "reservation", "RESERVATION_URL", "http://127.0.0.1:18082")
	run := uuid.NewString()
	person := "smoke-soon-" + run
	organizer := apitest.Email(person)

	// The first quarter hour more than five minutes away: soon enough for the
	// reminder, which goes 30 minutes before the start, and not so soon that
	// the reservation starts before the job runs. The room is open from 08:00
	// to 20:00 in a time zone where that quarter hour is near noon, so that
	// the test books it at any time of the day.
	start := time.Now().UTC().Add(5 * time.Minute).Truncate(15 * time.Minute).Add(15 * time.Minute)
	newRoom := map[string]any{
		"name":      "Smoke test of a reminder " + run,
		"capacity":  4,
		"openFrom":  "08:00",
		"openUntil": "20:00",
		"timeZone":  noonAt(start),
	}
	res := facility.As("smoke-staff-"+run, "staff").Do(http.MethodPost, "/rooms", newRoom)
	status(t, "register a room in Facility as a person of the staff", res, http.StatusCreated)
	var room struct {
		ID string `json:"id"`
	}
	res.JSON(t, &room)

	booking := map[string]any{
		"roomId":    room.ID,
		"startsAt":  start.Format(time.RFC3339),
		"endsAt":    start.Add(30 * time.Minute).Format(time.RFC3339),
		"attendees": 3,
	}
	res = reservations.As(person).Do(http.MethodPost, "/reservations", booking, apitest.Header("Idempotency-Key", "smoke-soon-"+run))
	status(t, "book the room for a period that starts soon", res, http.StatusCreated)
	var booked reservation
	res.JSON(t, &booked)

	mail := openMailbox(t)
	remindOrganizers(t)
	want := []string{"Reservation confirmed", "Reservation starts soon"}
	got := mail.mailTo(t, organizer, len(want))
	if strings.Join(got, "; ") != strings.Join(want, "; ") {
		t.Fatalf("the organizer got the mails %q, want %q", got, want)
	}
	const reminderText = "Your reservation of a room starts soon."
	if texts := mail.textsTo(t, organizer, reminderText); len(texts) != 1 || !strings.Contains(texts[0], booked.ID) {
		t.Fatalf("%d mails to the organizer say %q, want one, about the reservation %s:\n%s",
			len(texts), reminderText, booked.ID, strings.Join(texts, "\n---\n"))
	}

	// The reservation was reminded of its start: another run, an invocation
	// of its own, reminds nobody of it again.
	time.Sleep(time.Second)
	remindOrganizers(t)
	got = mail.mailTo(t, organizer, len(want))
	if strings.Join(got, "; ") != strings.Join(want, "; ") {
		t.Fatalf("after a second run of the job, the organizer got the mails %q, want %q", got, want)
	}
	t.Logf("ok: the job remind-organizers went from its schedule through the queue and the consumer of Reservation, the outbox, the event bus, and Notification to the organizer, once")
}

// noonAt returns a time zone in which t is between 11:00 and 13:00: Etc/GMT
// with the offset from UTC that puts the hour of t at noon. The names of
// Etc/GMT have the sign of POSIX, the opposite of ISO 8601: Etc/GMT-9 is
// 9 hours ahead of UTC.
func noonAt(t time.Time) string {
	ahead := 12 - t.UTC().Hour()
	switch {
	case ahead == 0:
		return "UTC"
	case ahead > 0:
		return fmt.Sprintf("Etc/GMT-%d", ahead)
	default:
		return fmt.Sprintf("Etc/GMT+%d", -ahead)
	}
}

// remindOrganizers runs the job remind-organizers of Reservation once.
func remindOrganizers(t *testing.T) {
	t.Helper()
	t.Logf("%s", runJob(t, exec.CommandContext(t.Context(), "make", "-s", "job", "CONTEXT=reservation", "JOB=remind-organizers")))
}

// runJob runs a job once with cmd, `make job` with the context and the name
// of the job, the target of make that a person uses
// (docs/guides/run-locally.md), and returns what it printed.
func runJob(t *testing.T, cmd *exec.Cmd) string {
	t.Helper()
	cmd.Dir = repository
	// The make of this test is not that of `make smoke`, whose flags, such
	// as those of its jobs, are not its own.
	cmd.Env = withoutMake(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(cmd.Args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func withoutMake(env []string) []string {
	var kept []string
	for _, variable := range env {
		name, _, _ := strings.Cut(variable, "=")
		if name != "MAKEFLAGS" && name != "MAKELEVEL" && name != "MFLAGS" {
			kept = append(kept, variable)
		}
	}
	return kept
}
