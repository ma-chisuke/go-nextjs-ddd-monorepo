import Link from "next/link";

import { organizerText, type Viewer } from "../organizer";
import { formatPeriod, localPeriod } from "../period";
import type { Room } from "../room";
import type { Reservation } from "../server/reservations";

/**
 * What a reservation is: its room, and whether the room is retired, its
 * period in the time zone of the room, its attendees, its organizer as the
 * person who signed in sees it, and its status. Without the room, which
 * Facility may fail to give, the period shows in UTC.
 */
export function ReservationDetails({
  reservation,
  room,
  person,
}: {
  reservation: Reservation;
  room: Room | undefined;
  /** The person who signed in. */
  person: Viewer;
}) {
  const timeZone = room?.timeZone ?? "UTC";
  const period = localPeriod(reservation.startsAt, reservation.endsAt, timeZone);
  return (
    <dl className="details">
      <dt>Room</dt>
      <dd>
        {room ? (
          <>
            <Link href={`/rooms/${room.id}`}>{room.name}</Link>
            {room.retired ? " (retired)" : null}
          </>
        ) : (
          "The room cannot be read now."
        )}
      </dd>
      <dt>When</dt>
      <dd>
        {formatPeriod(period)} ({timeZone})
      </dd>
      <dt>Attendees</dt>
      <dd>{reservation.attendees}</dd>
      <dt>Organizer</dt>
      <dd>{organizerText(reservation, person)}</dd>
      <dt>Status</dt>
      <dd>
        <span className={`status-badge ${reservation.status}`}>
          {reservation.status === "confirmed" ? "Confirmed" : "Cancelled"}
        </span>
      </dd>
    </dl>
  );
}
