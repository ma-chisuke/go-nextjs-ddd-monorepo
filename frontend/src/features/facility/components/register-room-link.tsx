import Link from "next/link";

import { findCurrentPerson } from "@/lib/session/server/session";

import { mayRegisterRooms } from "../registration";

/**
 * The link to the form that registers a room, for staff alone: nobody else
 * may register one. It reads the session of the request, so the page renders
 * it behind <Suspense>.
 */
export async function RegisterRoomLink() {
  const person = await findCurrentPerson();
  if (person === undefined || !mayRegisterRooms(person)) {
    return null;
  }
  return (
    <p>
      <Link href="/rooms/new">Register a room</Link>
    </p>
  );
}
