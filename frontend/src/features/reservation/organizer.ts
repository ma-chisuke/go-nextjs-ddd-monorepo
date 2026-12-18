// Who organized a reservation, as the person who signed in sees it, and who
// may change it. The organizer of a booking is the person who signed in
// (TPL-0030), and the Reservation API names the organizer by the id alone,
// never by the email address, so that a person does not read the addresses
// of the others. A reservation from before people signed in to book has no
// organizer id. Pure logic, so that the unit tests run it without Next.js
// (make test-frontend).
//
// Only the organizer reschedules a reservation; the organizer, or a person
// with the role staff, cancels it. The page offers each form only to those
// who may use it, and the API refuses anyone else with the problem
// not-the-organizer all the same: the API decides.

import type { components } from "../../lib/api/reservation.gen.ts";

type Reservation = components["schemas"]["Reservation"];

/** The person who signed in, as far as the rules of a reservation need. */
export interface Viewer {
  /** The id of the person at the provider, as the token of a call names it. */
  id: string;
  /** The roles of the person, such as "staff". */
  roles: readonly string[];
}

/** The role of the people who run the rooms, as the Reservation API names it. */
const staffRole = "staff";

/** Whether the person who signed in booked the reservation, and so organizes it. */
export function isOrganizer(
  reservation: Pick<Reservation, "organizerId">,
  person: Pick<Viewer, "id">,
): boolean {
  return reservation.organizerId === person.id;
}

/** Whether the person who signed in may reschedule the reservation: only its organizer may. */
export function mayReschedule(
  reservation: Pick<Reservation, "organizerId">,
  person: Pick<Viewer, "id">,
): boolean {
  return isOrganizer(reservation, person);
}

/** Whether the person who signed in may cancel the reservation: its organizer may, and so may staff. */
export function mayCancel(reservation: Pick<Reservation, "organizerId">, person: Viewer): boolean {
  return isOrganizer(reservation, person) || person.roles.includes(staffRole);
}

/** How the page of a reservation names its organizer to the person who signed in. */
export function organizerText(
  reservation: Pick<Reservation, "organizerId">,
  person: Pick<Viewer, "id">,
): string {
  if (isOrganizer(reservation, person)) {
    return "You";
  }
  return reservation.organizerId === undefined
    ? "Not recorded: the reservation was booked before people signed in to book"
    : "Another person";
}
