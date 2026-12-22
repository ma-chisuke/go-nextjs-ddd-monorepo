-- name: InsertRoom :one
INSERT INTO rooms (id, name, capacity, open_from, open_until, time_zone, created_at)
VALUES (
    sqlc.arg(id), sqlc.arg(name), sqlc.arg(capacity), sqlc.arg(open_from),
    sqlc.arg(open_until), sqlc.arg(time_zone), sqlc.arg(created_at)
)
RETURNING id, name, capacity, open_from, open_until, time_zone, created_at, retired_at, version;

-- name: GetRoom :one
-- The room with the id, in use or retired.
SELECT id, name, capacity, open_from, open_until, time_zone, created_at, retired_at, version
FROM rooms
WHERE id = sqlc.arg(id);

-- name: ListRooms :many
-- One page of the rooms in use in the order of (name, id), after the given
-- pair. A retired room is in no page.
SELECT id, name, capacity, open_from, open_until, time_zone, created_at, retired_at, version
FROM rooms
WHERE retired_at IS NULL
    AND (name, id) > (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
ORDER BY name, id
LIMIT sqlc.arg(page_size);

-- name: RetireRoom :one
-- Retires the room at the instant, unless it is retired already, and gives
-- it its next version: a room is retired once, and keeps the moment. No row
-- comes back for a room that is retired already, or that does not exist. Of
-- two retirements at the same moment, the second waits for the lock of the
-- row, finds the room retired when the first commits, and changes nothing.
UPDATE rooms
SET retired_at = sqlc.arg(retired_at)::timestamptz, version = version + 1
WHERE id = sqlc.arg(id) AND retired_at IS NULL
RETURNING id, name, capacity, open_from, open_until, time_zone, created_at, retired_at, version;
