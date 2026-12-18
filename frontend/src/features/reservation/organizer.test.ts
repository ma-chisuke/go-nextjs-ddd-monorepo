import assert from "node:assert/strict";
import { test } from "node:test";

import { isOrganizer, mayCancel, mayReschedule, organizerText, type Viewer } from "./organizer.ts";

const ann: Viewer = { id: "ann", roles: [] };

test("the person who booked a reservation organizes it, by the id that the API gives", () => {
  assert.equal(isOrganizer({ organizerId: "ann" }, ann), true);
  assert.equal(isOrganizer({ organizerId: "bob" }, ann), false);
  // An id that differs only in case is another person.
  assert.equal(isOrganizer({ organizerId: "Ann" }, ann), false);
  // A reservation from before people signed in to book has no organizer id.
  assert.equal(isOrganizer({}, ann), false);
});

test("the page names the organizer without an address", () => {
  assert.equal(organizerText({ organizerId: "ann" }, ann), "You");
  assert.equal(organizerText({ organizerId: "bob" }, ann), "Another person");
  assert.equal(
    organizerText({}, ann),
    "Not recorded: the reservation was booked before people signed in to book",
  );
});

test("only the organizer reschedules a reservation, and the organizer or staff cancels it", () => {
  const mine = { organizerId: "ann" };
  const others = { organizerId: "bob" };
  const old = {};
  const sue: Viewer = { id: "sue", roles: ["staff"] };
  const auditor: Viewer = { id: "sue", roles: ["auditor"] };
  const cases: [string, { organizerId?: string }, Viewer, boolean, boolean][] = [
    ["the organizer", mine, ann, true, true],
    ["the organizer, of the staff", mine, { ...ann, roles: ["staff"] }, true, true],
    ["another person", others, ann, false, false],
    ["staff, on the reservation of another person", others, sue, false, true],
    ["a person with another role", others, auditor, false, false],
    ["a person, on a reservation without an organizer id", old, ann, false, false],
    ["staff, on a reservation without an organizer id", old, sue, false, true],
  ];
  for (const [name, reservation, person, reschedule, cancel] of cases) {
    assert.equal(mayReschedule(reservation, person), reschedule, `${name} reschedules`);
    assert.equal(mayCancel(reservation, person), cancel, `${name} cancels`);
  }
});
