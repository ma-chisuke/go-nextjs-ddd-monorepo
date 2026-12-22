import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { connection } from "next/server";
import { Suspense } from "react";

import { RoomFacts } from "@/features/facility/components/room-facts";
import { RoomRetired } from "@/features/facility/components/room-retired";
import { RoomRetirement } from "@/features/facility/components/room-retirement";
import { getRoom } from "@/features/facility/server/rooms";
import { BookingSection } from "@/features/reservation/components/booking-section";
import { DayReservations } from "@/features/reservation/components/day-reservations";
import { ProblemNotice } from "@/lib/components/problem-notice";
import { isUuid } from "@/lib/input";
import { problemKind } from "@/lib/problem";
import { currentPerson } from "@/lib/session/server/session";
import { dateIn, isDate } from "@/lib/zoned-time";

import { reservationRoom } from "../../_compose/reservation-room";

type Props = PageProps<"/rooms/[roomId]">;

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  await currentPerson();
  const { roomId } = await params;
  const room = isUuid(roomId) ? await getRoom(roomId) : undefined;
  return { title: room?.ok ? room.value.name : "Room" };
}

/**
 * The page of a room: what the room is, and whether it is retired
 * (Facility); its reservations on one date with a form to book it
 * (Reservation); and, for staff, the action that retires it (Facility). The
 * date comes from the search parameter `date`, and is today in the time zone
 * of the room without it. The search parameter `retire=1` asks for the
 * second step of a retirement. A retired room shows its reservations, which
 * are its history, and no form to book it.
 */
export default function RoomPage({ params, searchParams }: Props) {
  return (
    <>
      <p>
        <Link href="/">All rooms</Link>
      </p>
      <Suspense fallback={<p>Loading the room…</p>}>
        <RoomScreen params={params} searchParams={searchParams} />
      </Suspense>
    </>
  );
}

async function RoomScreen({ params, searchParams }: Pick<Props, "params" | "searchParams">) {
  await currentPerson();
  const { roomId } = await params;
  if (!isUuid(roomId)) {
    notFound();
  }
  const found = await getRoom(roomId);
  if (!found.ok) {
    if (problemKind(found.problem) === "room-not-found") {
      notFound();
    }
    return (
      <>
        <h1>Room</h1>
        <ProblemNotice problem={found.problem} />
      </>
    );
  }
  const { date: asked, retire } = await searchParams;
  const room = reservationRoom(found.value);
  const heading = (
    <>
      <h1>{found.value.name}</h1>
      <RoomFacts room={found.value} />
      <RoomRetired room={found.value} />
    </>
  );
  const retirement = <RoomRetirement room={found.value} asked={retire === "1"} />;
  if (room === undefined) {
    return (
      <>
        {heading}
        <ProblemNotice
          problem={{
            title: "The time zone of this room is not known here.",
            detail: `This server cannot read times in ${found.value.timeZone}, so it shows no reservations.`,
          }}
        />
        {retirement}
      </>
    );
  }
  // Today depends on the moment of the request, never on the build.
  await connection();
  const today = dateIn(room.timeZone, new Date());
  const date = typeof asked === "string" && isDate(asked) ? asked : today;
  return (
    <>
      {heading}
      <DayReservations room={room} date={date} today={today} />
      <BookingSection room={room} date={date} today={today} />
      {retirement}
    </>
  );
}
