import assert from "node:assert/strict";
import { test } from "node:test";

import { fieldErrors, isProblem, problemKind, unavailable, type Problem } from "./problem.ts";

const traceId = "4bf92f3577b34da6a3ce929d0e0e4736";

const invalid: Problem = {
  type: "https://github.com/ma-chisuke/go-nextjs-ddd-monorepo/blob/main/docs/problems/invalid-request.md",
  title: "The request is not valid",
  status: 400,
  errors: [
    { pointer: "/startsAt", detail: "must be a date-time" },
    { pointer: "/startsAt", detail: "a second message for the same field" },
    { pointer: "/attendees/0", detail: "must be at least 1" },
    { pointer: "limit", detail: "must be at most 100" },
    { pointer: "", detail: "the body must be an object" },
  ],
  trace_id: traceId,
};

test("problemKind is the name of the page of the problem", () => {
  assert.equal(problemKind(invalid), "invalid-request");
  assert.equal(
    problemKind({
      type: "/docs/problems/room-already-booked.md",
      title: "",
      status: 409,
      trace_id: traceId,
    }),
    "room-already-booked",
  );
  assert.equal(
    problemKind({ type: "about:blank", title: "", status: 503, trace_id: traceId }),
    "about:blank",
  );
  // Only the extension .md comes off the name of the page.
  assert.equal(
    problemKind({ type: "/docs/problems/notes.mdx", title: "", status: 500, trace_id: traceId }),
    "notes.mdx",
  );
});

test("fieldErrors gives the first message of each field", () => {
  assert.deepEqual(fieldErrors(invalid), {
    startsAt: "must be a date-time",
    attendees: "must be at least 1",
    limit: "must be at most 100",
  });
});

test("fieldErrors of a problem without invalid parts is empty", () => {
  assert.deepEqual(
    fieldErrors({ type: "about:blank", title: "Conflict", status: 409, trace_id: traceId }),
    {},
  );
});

test("unavailable makes a problem of a failure that brought none, with the id of the trace", () => {
  assert.deepEqual(unavailable("Facility", traceId), {
    type: "about:blank",
    title: "Facility does not answer",
    status: 503,
    detail: "Try again in a moment.",
    trace_id: traceId,
  });
});

test("isProblem tells a problem from another answer", () => {
  for (const [value, expected] of [
    [invalid, true],
    [{ type: "about:blank", title: "x", status: 502, trace_id: traceId }, true],
    [{ title: "x", status: 502, trace_id: traceId }, false],
    [{ type: "about:blank", status: 502, trace_id: traceId }, false],
    [{ type: "about:blank", title: "x", trace_id: traceId }, false],
    [{ type: "about:blank", title: "x", status: "502", trace_id: traceId }, false],
    // A problem of an API that does not give the id of its trace is not one
    // that the API documents define.
    [{ type: "about:blank", title: "x", status: 502 }, false],
    [{ type: "about:blank", title: "x", status: 502, trace_id: 4 }, false],
    ["Bad Gateway", false],
    [null, false],
    [undefined, false],
  ] as const) {
    assert.equal(isProblem(value), expected, JSON.stringify(value));
  }
});
