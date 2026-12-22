import assert from "node:assert/strict";
import { test } from "node:test";

import type { Problem } from "../../lib/problem.ts";
import {
  blankRetirement,
  mayRetireRooms,
  readRetirement,
  retirementFailed,
  retirementMoment,
  retirementRefused,
} from "./retirement.ts";

const roomId = "01a1eeef-dde4-79b2-b195-89894d81fb14";

const traceId = "4bf92f3577b34da6a3ce929d0e0e4736";

function form(fields: Record<string, string>): FormData {
  const data = new FormData();
  for (const [name, value] of Object.entries(fields)) {
    data.set(name, value);
  }
  return data;
}

function problem(kind: string, status: number, extra: Partial<Problem> = {}): Problem {
  return {
    type: `https://example.com/docs/problems/${kind}.md`,
    title: `Title of ${kind}`,
    status,
    trace_id: traceId,
    ...extra,
  };
}

test("only a person with the role staff may retire a room", () => {
  assert.equal(mayRetireRooms({ roles: ["staff"] }), true);
  assert.equal(mayRetireRooms({ roles: ["auditor", "staff"] }), true);
  assert.equal(mayRetireRooms({ roles: [] }), false);
  assert.equal(mayRetireRooms({ roles: ["auditor"] }), false);
  assert.equal(mayRetireRooms({ roles: ["Staff", "staff-of-another-site"] }), false);
});

test("a person who may not retire a room reads why, and which role it needs", () => {
  assert.deepEqual(retirementRefused, {
    title: "Only staff retires rooms.",
    detail:
      "Retiring a room needs the role staff, which you do not have. If you run rooms, ask for the role where you sign in, then sign in again.",
  });
});

test("a form that nobody has submitted shows no message", () => {
  assert.deepEqual(blankRetirement, {});
});

test("a form retires the room that it names", () => {
  assert.deepEqual(readRetirement(form({ roomId: ` ${roomId} ` })), { ok: true, roomId });
});

test("a form that names no room retires nothing, and asks to reload the page", () => {
  for (const fields of [{}, { roomId: "" }, { roomId: "room-1" }] as Record<string, string>[]) {
    assert.deepEqual(
      readRetirement(form(fields)),
      {
        ok: false,
        state: {
          notice: {
            title: "This form cannot be read.",
            detail: "Reload the page, and retire the room again.",
          },
        },
      },
      JSON.stringify(fields),
    );
  }
});

test("a refusal of the API shows the same words as the screen", () => {
  assert.deepEqual(
    retirementFailed(
      problem("forbidden", 403, { detail: "Retiring a room needs the role staff." }),
    ),
    { state: { notice: { ...retirementRefused, trace_id: traceId } }, stale: false },
  );
});

test("a room that was retired already says so, and the page reads the room again", () => {
  assert.deepEqual(retirementFailed(problem("room-retired", 409)), {
    state: {
      notice: {
        title: "This room was retired already.",
        detail:
          "Somebody retired it after you opened this page, so nothing changed. The page now shows when the room was retired.",
        trace_id: traceId,
      },
    },
    stale: true,
  });
});

test("any other problem shows as it is, and the page stays as it is", () => {
  for (const [kind, status] of [
    ["room-not-found", 404],
    ["too-many-conflicts", 409],
    ["internal-error", 500],
  ] as const) {
    assert.deepEqual(
      retirementFailed(problem(kind, status, { detail: "Try again later." })),
      {
        state: {
          notice: { title: `Title of ${kind}`, detail: "Try again later.", trace_id: traceId },
        },
        stale: false,
      },
      kind,
    );
  }
});

test("the moment of a retirement is written on the clocks of the room, with its zone", () => {
  assert.equal(
    retirementMoment("2026-12-23T01:15:42Z", "Asia/Tokyo"),
    "Wednesday 23 December 2026, 10:15 (Asia/Tokyo)",
  );
  // Another zone, another date: the date is that of the room too.
  assert.equal(
    retirementMoment("2026-12-23T01:15:42Z", "America/Los_Angeles"),
    "Tuesday 22 December 2026, 17:15 (America/Los_Angeles)",
  );
  assert.equal(
    retirementMoment("2026-12-23T01:15:42+09:00", "UTC"),
    "Tuesday 22 December 2026, 16:15 (UTC)",
  );
});

test("a zone that JavaScript does not know writes the moment in UTC, and says so", () => {
  assert.equal(
    retirementMoment("2026-12-23T01:15:42Z", "Mars/Olympus_Mons"),
    "Wednesday 23 December 2026, 01:15 (UTC)",
  );
});
