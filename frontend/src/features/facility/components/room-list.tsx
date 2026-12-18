import Link from "next/link";

import { ProblemNotice } from "@/lib/components/problem-notice";
import { currentPerson } from "@/lib/session/server/session";

import { listRooms } from "../server/rooms";
import { RoomFacts } from "./room-facts";

/**
 * The rooms, each with a link to its page. It reads them from the
 * Facility API when the page is requested, for the person who signed in, so
 * the page that shows it wraps it in <Suspense>.
 */
export async function RoomList() {
  await currentPerson();
  const rooms = await listRooms();
  if (!rooms.ok) {
    return <ProblemNotice problem={rooms.problem} />;
  }
  if (rooms.value.length === 0) {
    return <p>No room is registered yet.</p>;
  }
  return (
    <ul className="cards" aria-label="Rooms">
      {rooms.value.map((room) => (
        <li key={room.id} className="card">
          <h2>
            <Link href={`/rooms/${room.id}`}>{room.name}</Link>
          </h2>
          <RoomFacts room={room} />
        </li>
      ))}
    </ul>
  );
}
