// The retirement of a room: who may retire one, how the Server Function reads
// the form that retires it, what the screen says about each problem of the
// Facility API, and how the page of a room writes the moment of its
// retirement. Pure logic, so that the unit tests run it without Next.js (make
// test-frontend). See docs/contexts/facility/ for the rules of a retirement.
//
// A retirement cannot be undone, so the page of a room asks once more before
// it sends one. The action on the page is a link to the same page with the
// search parameter `retire=1`, which shows what a retirement does and the form
// that sends it (components/retirement-form.tsx). Both steps are plain HTML,
// so neither needs a script in the browser.
// Only staff retires a room: the page offers the action to staff alone, and
// the API refuses anyone else with the problem forbidden all the same.

import { formText, isUuid, problemNotice, type Notice } from "../../lib/input.ts";
import { problemKind, type Problem } from "../../lib/problem.ts";
import { formatDate, isTimeZone, wallTime } from "../../lib/zoned-time.ts";
import { staffRole } from "./registration.ts";

/** What the form that retires a room shows after a submit that did not retire it. */
export interface RetirementState {
  /** A message about the retirement. */
  notice?: Notice;
}

/** The state of a form that nobody has submitted yet. */
export const blankRetirement: RetirementState = {};

/** Whether the person who signed in may retire a room: only staff may. */
export function mayRetireRooms(person: { roles: readonly string[] }): boolean {
  return person.roles.includes(staffRole);
}

/** What the screen says to a person who may not retire a room, instead of the form. */
export const retirementRefused: Notice = {
  title: "Only staff retires rooms.",
  detail: `Retiring a room needs the role ${staffRole}, which you do not have. If you run rooms, ask for the role where you sign in, then sign in again.`,
};

/** The room that a submitted form retires, or what the form shows when it names none. */
export function readRetirement(
  form: FormData,
): { ok: true; roomId: string } | { ok: false; state: RetirementState } {
  const roomId = formText(form, "roomId");
  if (!isUuid(roomId)) {
    return {
      ok: false,
      state: {
        notice: {
          title: "This form cannot be read.",
          detail: "Reload the page, and retire the room again.",
        },
      },
    };
  }
  return { ok: true, roomId };
}

/**
 * What the form says about a problem of the Facility API, and whether the
 * page must read the room again, because the room is not what the page
 * showed. Any problem but the two below shows as it is.
 */
export function retirementFailed(problem: Problem): { state: RetirementState; stale: boolean } {
  switch (problemKind(problem)) {
    case "forbidden":
      return { state: { notice: problemNotice(problem, retirementRefused) }, stale: false };
    case "room-retired":
      // Another person, or another page, retired the room first: the room is
      // as the person wanted it, and the page shows since when.
      return {
        state: {
          notice: problemNotice(problem, {
            title: "This room was retired already.",
            detail:
              "Somebody retired it after you opened this page, so nothing changed. The page now shows when the room was retired.",
          }),
        },
        stale: true,
      };
  }
  return { state: { notice: problemNotice(problem) }, stale: false };
}

/**
 * The moment of a retirement as the pages write other times, such as
 * "Wednesday 23 December 2026, 10:15 (Asia/Tokyo)": on the clocks of the time
 * zone of the room, or of UTC when JavaScript does not know that zone.
 * `retiredAt` is an instant as the API gives it (RFC 3339).
 */
export function retirementMoment(retiredAt: string, timeZone: string): string {
  const zone = isTimeZone(timeZone) ? timeZone : "UTC";
  const wall = wallTime(new Date(retiredAt), zone);
  return `${formatDate(wall.date)}, ${wall.time} (${zone})`;
}
