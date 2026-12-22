import { ProblemNotice } from "@/lib/components/problem-notice";
import { currentPerson } from "@/lib/session/server/session";

import { mayRetireRooms, retirementRefused } from "../retirement";
import type { Room } from "../server/rooms";
import { RetirementForm } from "./retirement-form";

/**
 * The action that retires a room, on the page of the room, for staff alone.
 * Anyone else gets no action, and reads why when the address asks for the
 * second step. It reads the session of the request, so the page renders it
 * behind <Suspense>. The API refuses anyone but staff all the same.
 */
export async function RoomRetirement({
  room,
  asked,
}: {
  room: Room;
  /** Whether the address asks for the second step, the form that sends the retirement. */
  asked: boolean;
}) {
  const person = await currentPerson();
  if (!mayRetireRooms(person)) {
    return asked && room.retiredAt === null ? <ProblemNotice problem={retirementRefused} /> : null;
  }
  return (
    <RetirementForm
      room={{ id: room.id, name: room.name, retired: room.retiredAt !== null }}
      asked={asked}
    />
  );
}
