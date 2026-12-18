import type { Metadata } from "next";
import Link from "next/link";
import { Suspense } from "react";

import { RoomRegistration } from "@/features/facility/components/room-registration";
import { timeZoneNames } from "@/lib/zoned-time";

export const metadata: Metadata = { title: "Register a room" };

// Only staff gets the form, so the page reads the session of the request,
// behind <Suspense>. The list of time zones is the one that the server knows,
// so that the browser renders the same options.
export default function RegisterRoomPage() {
  return (
    <>
      <p>
        <Link href="/">All rooms</Link>
      </p>
      <h1>Register a room</h1>
      <Suspense fallback={<p>Loading the form…</p>}>
        <RoomRegistration timeZones={timeZoneNames()} />
      </Suspense>
    </>
  );
}
