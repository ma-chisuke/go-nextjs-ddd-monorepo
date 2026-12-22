-- name: RecordFact :execrows
-- Record a fact in the inbox of Reservation (TPL-0031), unless it is
-- recorded already: then no row is inserted. When another transaction has
-- recorded the fact and not ended yet, this waits for it, and inserts only if
-- that transaction rolls back. The time is that of the transaction, which
-- the database knows: the use case hands the inbox no clock.
INSERT INTO inbox (fact_id, event_id, event_type, handled_at)
VALUES (sqlc.arg(fact_id), sqlc.arg(event_id), sqlc.arg(event_type), now())
ON CONFLICT (fact_id) DO NOTHING;

-- name: DeleteJobInvocations :execrows
-- Delete the facts of the invocations of the jobs of Reservation, whose type
-- starts with the prefix of its jobs (reservation.job.), that were handled
-- before the instant: no delivery of them can come any more
-- (job.InvocationRetention, TPL-0036). The facts of events stay.
DELETE FROM inbox
WHERE starts_with(event_type, sqlc.arg(prefix)::text)
  AND handled_at < sqlc.arg(before)::timestamptz;
