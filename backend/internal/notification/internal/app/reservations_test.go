package app

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTheTextOfEachMail(t *testing.T) {
	t.Parallel()
	// Times with an offset, to show that the mail writes them in UTC.
	tokyo := time.FixedZone("JST", 9*60*60)
	booking := Booking{
		Reservation: uuid.MustParse("0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a"),
		Room:        uuid.MustParse("0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f"),
		Start:       time.Date(2026, 11, 20, 10, 0, 0, 0, tokyo),
		End:         time.Date(2026, 11, 20, 11, 0, 0, 0, tokyo),
		Organizer:   "organizer@example.com",
	}
	tests := []struct {
		name string
		got  Message
		want Message
	}{
		{
			name: "confirmation",
			got:  confirmedMail(Confirmation{Booking: booking, Attendees: 4}),
			want: Message{
				To:      "organizer@example.com",
				Subject: "Reservation confirmed: Fri, 20 Nov 2026 01:00 UTC",
				Body: "Your reservation of a room is confirmed.\n" +
					"\n" +
					"Reservation: 0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a\n" +
					"Room:        0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f\n" +
					"From:        Fri, 20 Nov 2026 01:00 UTC\n" +
					"Until:       Fri, 20 Nov 2026 02:00 UTC\n" +
					"Attendees:   4\n",
			},
		},
		{
			name: "rescheduling",
			got:  rescheduledMail(Rescheduling{Booking: booking, Attendees: 6}),
			want: Message{
				To:      "organizer@example.com",
				Subject: "Reservation rescheduled: Fri, 20 Nov 2026 01:00 UTC",
				Body: "Your reservation of a room is rescheduled.\n" +
					"This period and these attendees replace the ones before.\n" +
					"\n" +
					"Reservation: 0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a\n" +
					"Room:        0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f\n" +
					"From:        Fri, 20 Nov 2026 01:00 UTC\n" +
					"Until:       Fri, 20 Nov 2026 02:00 UTC\n" +
					"Attendees:   6\n",
			},
		},
		{
			name: "cancellation because the room was retired",
			got:  cancelledMail(Cancellation{Booking: booking, RoomRetired: true}),
			want: Message{
				To:      "organizer@example.com",
				Subject: "Reservation cancelled: Fri, 20 Nov 2026 01:00 UTC",
				Body: "Your reservation of a room is cancelled.\n" +
					"The room was retired and can no longer be booked, so the reservation was cancelled.\n" +
					"Book another room for this period.\n" +
					"\n" +
					"Reservation: 0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a\n" +
					"Room:        0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f\n" +
					"From:        Fri, 20 Nov 2026 01:00 UTC\n" +
					"Until:       Fri, 20 Nov 2026 02:00 UTC\n",
			},
		},
		{
			name: "cancellation",
			got:  cancelledMail(Cancellation{Booking: booking}),
			want: Message{
				To:      "organizer@example.com",
				Subject: "Reservation cancelled: Fri, 20 Nov 2026 01:00 UTC",
				Body: "Your reservation of a room is cancelled.\n" +
					"The room is free again for this period.\n" +
					"\n" +
					"Reservation: 0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a\n" +
					"Room:        0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f\n" +
					"From:        Fri, 20 Nov 2026 01:00 UTC\n" +
					"Until:       Fri, 20 Nov 2026 02:00 UTC\n",
			},
		},
		{
			name: "reminder",
			got:  reminderMail(Reminder{Booking: booking, Attendees: 5}),
			want: Message{
				To:      "organizer@example.com",
				Subject: "Reservation starts soon: Fri, 20 Nov 2026 01:00 UTC",
				Body: "Your reservation of a room starts soon.\n" +
					"\n" +
					"Reservation: 0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a\n" +
					"Room:        0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f\n" +
					"From:        Fri, 20 Nov 2026 01:00 UTC\n" +
					"Until:       Fri, 20 Nov 2026 02:00 UTC\n" +
					"Attendees:   5\n",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.got != tt.want {
				t.Errorf("the mail is\n%+v\nwant\n%+v", tt.got, tt.want)
			}
		})
	}
}
