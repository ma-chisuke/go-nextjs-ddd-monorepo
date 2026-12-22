"use client";

import Link from "next/link";
import { useActionState, useRef } from "react";

import { ProblemNotice } from "@/lib/components/problem-notice";
import { useFocusOnProblem } from "@/lib/components/use-focus-on-problem";

import { retireRoom } from "../actions";
import { blankRetirement } from "../retirement";

const section = "retirement";
const noticeId = `${section}-notice`;

/**
 * The two steps that retire a room (retirement.ts): a link to the same page
 * with `retire=1`, and there the form that says what a retirement does and
 * sends it. After a retirement, the page shows the room as retired. The
 * component stays on the page of a retired room, so that the notice of the
 * last submit stays when the page reads the room again.
 */
export function RetirementForm({
  room,
  asked,
}: {
  room: { id: string; name: string; retired: boolean };
  /** Whether the address asks for the second step. */
  asked: boolean;
}) {
  const [state, action, pending] = useActionState(retireRoom, blankRetirement);
  const formRef = useRef<HTMLFormElement>(null);
  const noticeRef = useRef<HTMLDivElement>(null);
  useFocusOnProblem(state, formRef, noticeRef);
  const notice = state.notice ? (
    <ProblemNotice problem={state.notice} id={noticeId} ref={noticeRef} />
  ) : null;

  if (room.retired) {
    return notice;
  }
  return (
    <section aria-labelledby={`${section}-heading`} id={section}>
      <h2 id={`${section}-heading`}>Retire the room</h2>
      {asked ? (
        <form action={action} ref={formRef} className="form">
          <input type="hidden" name="roomId" value={room.id} />
          {notice}
          <p>
            A retired room leaves the list of rooms and takes no booking from then on, and its
            reservations that have not ended are cancelled. A retirement cannot be undone, and the
            room keeps its name: no new room can be called “{room.name}”.
          </p>
          <div className="actions">
            <button type="submit" className="danger" disabled={pending}>
              Retire the room
            </button>
            <Link href={`/rooms/${room.id}`}>Keep the room</Link>
            <p role="status" className="pending">
              {pending ? "Retiring the room…" : ""}
            </p>
          </div>
        </form>
      ) : (
        <p>
          A room that is no longer in use can be retired.{" "}
          <Link href={`/rooms/${room.id}?retire=1#${section}`}>Retire this room</Link>
        </p>
      )}
    </section>
  );
}
