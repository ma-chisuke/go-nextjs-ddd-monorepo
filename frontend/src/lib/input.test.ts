import assert from "node:assert/strict";
import { test } from "node:test";

import { formText, isUuid, problemFieldErrors, problemNotice, wholeNumber } from "./input.ts";

test("formText gives the text of a field without the spaces around it", () => {
  const form = new FormData();
  form.set("name", "  Aoba ");
  form.set("file", new Blob(["x"]), "x.txt");
  assert.equal(formText(form, "name"), "Aoba");
  assert.equal(formText(form, "missing"), "");
  assert.equal(formText(form, "file"), "");
});

test("wholeNumber accepts decimal digits inside the limits", () => {
  assert.equal(wholeNumber("8", 1, 1000), 8);
  assert.equal(wholeNumber("1", 1, 1000), 1);
  assert.equal(wholeNumber("1000", 1, 1000), 1000);
  assert.equal(wholeNumber("0", 1, 1000), undefined);
  assert.equal(wholeNumber("1001", 1, 1000), undefined);
  assert.equal(wholeNumber("2.5", 1, 1000), undefined);
  assert.equal(wholeNumber("1e2", 1, 1000), undefined);
  assert.equal(wholeNumber("-3", 1, 1000), undefined);
  assert.equal(wholeNumber("", 1, 1000), undefined);
});

test("isUuid accepts the ids of the APIs only", () => {
  assert.equal(isUuid("01a1eeef-dde4-79b2-b195-89894d81fb14"), true);
  assert.equal(isUuid("01A1EEEF-DDE4-79B2-B195-89894D81FB14"), true);
  assert.equal(isUuid("01a1eeef-dde4-79b2-b195-89894d81fb1"), false);
  assert.equal(isUuid("../01a1eeef-dde4-79b2-b195-89894d81fb14"), false);
  assert.equal(isUuid("01a1eeef-dde4-79b2-b195-89894d81fb14/.."), false);
  assert.equal(isUuid("../rooms"), false);
  assert.equal(isUuid(""), false);
});

test("problemFieldErrors names the fields of the form that a problem points at", () => {
  const problem = {
    type: "/docs/problems/validation-error.md",
    title: "The request is not valid",
    status: 422,
    trace_id: "4bf92f3577b34da6a3ce929d0e0e4736",
    errors: [
      { pointer: "/startsAt", detail: "must be a date-time" },
      { pointer: "/roomId", detail: "must be a uuid" },
      { pointer: "/attendees", detail: "must be at least 1" },
    ],
  };
  assert.deepEqual(problemFieldErrors(problem, { startsAt: "start", attendees: "attendees" }), {
    start: "must be a date-time",
    attendees: "must be at least 1",
  });
  // Two parts that one field stands for show the message of the first.
  assert.deepEqual(problemFieldErrors(problem, { startsAt: "period", roomId: "period" }), {
    period: "must be a date-time",
  });
});

test("problemNotice shows the problem as it is, with the id of its trace", () => {
  const conflict = {
    type: "about:blank",
    title: "Conflict",
    status: 409,
    trace_id: "4bf92f3577b34da6a3ce929d0e0e4736",
  };
  assert.deepEqual(problemNotice(conflict), {
    title: "Conflict",
    trace_id: "4bf92f3577b34da6a3ce929d0e0e4736",
  });
  assert.deepEqual(problemNotice({ ...conflict, detail: "Why" }), {
    title: "Conflict",
    detail: "Why",
    trace_id: "4bf92f3577b34da6a3ce929d0e0e4736",
  });
});

test("problemNotice says a problem in the words of the screen, with the id of the problem", () => {
  const problem = {
    type: "/docs/problems/room-already-booked.md",
    title: "Room already booked",
    status: 409,
    detail: "The words of the API",
    trace_id: "0af7651916cd43dd8448eb211c80319c",
  };
  assert.deepEqual(problemNotice(problem, { title: "Choose another period." }), {
    title: "Choose another period.",
    trace_id: "0af7651916cd43dd8448eb211c80319c",
  });
  assert.deepEqual(
    problemNotice(problem, {
      title: "Choose another period.",
      detail: "The day is full.",
      trace_id: "an id of the words, which the problem replaces",
    }),
    {
      title: "Choose another period.",
      detail: "The day is full.",
      trace_id: "0af7651916cd43dd8448eb211c80319c",
    },
  );
});
