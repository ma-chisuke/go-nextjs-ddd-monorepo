-- name: InsertOutboxEvent :exec
INSERT INTO outbox (id, event_type, subject, sequence, payload, created_at)
VALUES (
    sqlc.arg(id), sqlc.arg(event_type), sqlc.arg(subject)::text, sqlc.arg(sequence)::bigint,
    sqlc.arg(payload), sqlc.arg(created_at)
);

-- name: LockUnpublishedEvents :many
-- Up to batch_size events that wait, the oldest first, locked until the end
-- of the transaction. An event is left out while an earlier event of its
-- subject waits, one with a lower sequence, or with the same sequence and a
-- lower id: the relay publishes the events of one subject in that order
-- (TPL-0031). The earlier event may wait because the broker refused it,
-- because its row cannot be read, or because another relay holds it now. So
-- one call takes at most one event of a subject. The events that another
-- relay holds are left out as well, so two relays never take the same event
-- at once.
SELECT waiting.id, waiting.subject, waiting.sequence, waiting.payload
FROM outbox AS waiting
WHERE waiting.published_at IS NULL
    AND NOT EXISTS (
        SELECT 1
        FROM outbox AS earlier
        WHERE earlier.published_at IS NULL
            AND earlier.subject = waiting.subject
            AND (earlier.sequence, earlier.id) < (waiting.sequence, waiting.id)
    )
ORDER BY waiting.id
LIMIT sqlc.arg(batch_size)
FOR UPDATE OF waiting SKIP LOCKED;

-- name: MarkEventsPublished :execrows
UPDATE outbox
SET published_at = sqlc.arg(published_at)::timestamptz
WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND published_at IS NULL;

-- name: DeletePublishedEvents :execrows
DELETE FROM outbox
WHERE published_at < sqlc.arg(before)::timestamptz;

-- name: OldestUnpublishedEvent :one
-- When the oldest event that waits was recorded, for the metric of the relay
-- (TPL-0035): one row of the index of the events that wait, the first by id,
-- a UUID version 7 that grows with the time of the change.
SELECT waiting.created_at
FROM outbox AS waiting
WHERE waiting.published_at IS NULL
ORDER BY waiting.id
LIMIT 1;
