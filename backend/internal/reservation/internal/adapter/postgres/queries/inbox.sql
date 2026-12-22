-- name: RecordFact :execrows
-- Record a fact in the inbox of Reservation (TPL-0031), unless it is
-- recorded already: then no row is inserted. When another transaction has
-- recorded the fact and not ended yet, this waits for it, and inserts only if
-- that transaction rolls back. The time is that of the transaction, which
-- the database knows: the use case hands the inbox no clock.
INSERT INTO inbox (fact_id, event_id, event_type, handled_at)
VALUES (sqlc.arg(fact_id), sqlc.arg(event_id), sqlc.arg(event_type), now())
ON CONFLICT (fact_id) DO NOTHING;
