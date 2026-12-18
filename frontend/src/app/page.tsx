import { Suspense } from "react";

import { RegisterRoomLink } from "@/features/facility/components/register-room-link";
import { RoomList } from "@/features/facility/components/room-list";

export default function RoomsPage() {
  return (
    <>
      <h1>Rooms</h1>
      <Suspense fallback={null}>
        <RegisterRoomLink />
      </Suspense>
      <Suspense fallback={<p>Loading the rooms…</p>}>
        <RoomList />
      </Suspense>
    </>
  );
}
