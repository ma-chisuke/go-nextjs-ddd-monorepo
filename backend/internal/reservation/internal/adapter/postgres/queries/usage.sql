-- name: SummarizeRoomUsage :one
-- Write the usage of each room on each day of UTC from the midnight since up
-- to the midnight until, as domain.UsageOf computes it, in one statement:
-- the confirmed reservations that start in that time, by the day of UTC of
-- their start and their room, each counted whole. A row whose numbers are the
-- same stays as it is; a row whose numbers changed takes them with the time
-- of this summary; and the row of a day of that time on which no confirmed
-- reservation of the room starts any more goes. The parts of the statement
-- see one snapshot of the reservations and write rows apart, and it returns
-- how many rows it added or changed, and how many it deleted.
WITH summary AS (
    SELECT
        (starts_at AT TIME ZONE 'UTC')::date AS day,
        room_id,
        count(*)::integer AS reservations,
        (sum(extract(EPOCH FROM ends_at - starts_at)) / 60)::integer AS minutes
    FROM reservations
    WHERE status = 'confirmed'
        AND starts_at >= sqlc.arg(since)::timestamptz
        AND starts_at < sqlc.arg(until)::timestamptz
    GROUP BY 1, 2
),
removed AS (
    DELETE FROM room_usage AS u
    WHERE u.day >= (sqlc.arg(since)::timestamptz AT TIME ZONE 'UTC')::date
        AND u.day < (sqlc.arg(until)::timestamptz AT TIME ZONE 'UTC')::date
        AND NOT EXISTS (SELECT 1 FROM summary AS s WHERE s.day = u.day AND s.room_id = u.room_id)
    RETURNING 1
),
written AS (
    INSERT INTO room_usage (day, room_id, reservations, minutes, summarized_at)
    SELECT day, room_id, reservations, minutes, sqlc.arg(summarized_at)::timestamptz
    FROM summary
    ON CONFLICT (day, room_id) DO UPDATE
    SET reservations = excluded.reservations,
        minutes = excluded.minutes,
        summarized_at = excluded.summarized_at
    WHERE (room_usage.reservations, room_usage.minutes) IS DISTINCT FROM (excluded.reservations, excluded.minutes)
    RETURNING 1
)
SELECT
    (SELECT count(*) FROM written) AS written,
    (SELECT count(*) FROM removed) AS removed;
