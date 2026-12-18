// Who organized a reservation, as the person who signed in sees it. The
// organizer of a booking is the person who signed in (TPL-0030), and the
// Reservation API names the organizer by the id alone, never by the email
// address, so that a person does not read the addresses of the others. A
// reservation from before people signed in to book has no organizer id. Pure
// logic, so that the unit tests run it without Next.js (make test-frontend).

import type { components } from "../../lib/api/reservation.gen.ts";

type Reservation = components["schemas"]["Reservation"];

/** The person who signed in, as far as the organizer of a reservation needs. */
export interface Viewer {
  /** The id of the person at the provider, as the token of a call names it. */
  id: string;
}

/** Whether the person who signed in booked the reservation, and so organizes it. */
export function isOrganizer(
  reservation: Pick<Reservation, "organizerId">,
  person: Viewer,
): boolean {
  return reservation.organizerId === person.id;
}

/** How the page of a reservation names its organizer to the person who signed in. */
export function organizerText(
  reservation: Pick<Reservation, "organizerId">,
  person: Viewer,
): string {
  if (isOrganizer(reservation, person)) {
    return "You";
  }
  return reservation.organizerId === undefined
    ? "Not recorded: the reservation was booked before people signed in to book"
    : "Another person";
}
