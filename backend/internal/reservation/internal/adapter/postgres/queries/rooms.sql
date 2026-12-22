-- name: HoldRoom :exec
-- Hold the room, under the key of its lock, until the end of the
-- transaction: a booking or a rescheduling of the room holds it before it
-- reads the retirement of the room and decides. Any number of transactions
-- hold one room at the same time, and LockRoom waits for them all. It is a
-- statement of its own, because under read committed a statement reads what
-- was committed when it began: the read that follows sees a retirement whose
-- transaction ended while this one waited.
SELECT pg_advisory_xact_lock_shared(sqlc.arg(lock_key)::bigint);

-- name: LockRoom :exec
-- Lock the room, under the key of its lock, until the end of the
-- transaction, once no other transaction holds it, and keep every booking
-- and rescheduling of the room waiting in HoldRoom until then: the
-- transaction that records the retirement of the room takes it.
SELECT pg_advisory_xact_lock(sqlc.arg(lock_key)::bigint);

-- name: GetRoomRetirement :one
SELECT retired_at
FROM retired_rooms
WHERE room_id = sqlc.arg(room_id);

-- name: InsertRoomRetirement :exec
-- Record the retirement of the room, unless it is recorded already: a
-- retirement is final, and the first record stays.
INSERT INTO retired_rooms (room_id, retired_at, recorded_at)
VALUES (sqlc.arg(room_id), sqlc.arg(retired_at), sqlc.arg(recorded_at))
ON CONFLICT (room_id) DO NOTHING;
