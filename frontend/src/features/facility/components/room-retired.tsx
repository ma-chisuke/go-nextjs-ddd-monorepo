import { retirementMoment } from "../retirement";
import type { Room } from "../server/rooms";

/**
 * That a room is retired, and since when, on the clocks of the room; nothing
 * for a room in use. A retired room keeps its page, because the reservations
 * of the past name it.
 */
export function RoomRetired({ room }: { room: Room }) {
  if (room.retiredAt === null) {
    return null;
  }
  return (
    <p className="retired">
      This room was retired on {retirementMoment(room.retiredAt, room.timeZone)}, and is out of use
      for good.
    </p>
  );
}
