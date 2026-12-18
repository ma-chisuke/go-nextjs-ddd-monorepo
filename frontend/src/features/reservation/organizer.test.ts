import assert from "node:assert/strict";
import { test } from "node:test";

import { isOrganizer, organizerText } from "./organizer.ts";

const ann = { id: "ann" };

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
