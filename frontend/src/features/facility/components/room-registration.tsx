import { ProblemNotice } from "@/lib/components/problem-notice";
import { currentPerson } from "@/lib/session/server/session";

import { mayRegisterRooms, registrationRefused } from "../registration";
import { RoomForm } from "./room-form";

/**
 * The form that registers a room, for staff; anyone else reads why there is
 * no form. It reads the session of the request, so the page renders it
 * behind <Suspense>. The API refuses anyone but staff all the same.
 */
export async function RoomRegistration({ timeZones }: { timeZones: string[] }) {
  const person = await currentPerson();
  if (!mayRegisterRooms(person)) {
    return <ProblemNotice problem={registrationRefused} />;
  }
  return <RoomForm timeZones={timeZones} />;
}
