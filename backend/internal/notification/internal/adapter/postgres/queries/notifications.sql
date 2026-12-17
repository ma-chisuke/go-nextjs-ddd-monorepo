-- name: RecordNotification :execrows
-- Record the mail of a fact in the inbox of Notification (TPL-0031), unless
-- the mail of the fact is recorded already: then no row is inserted. When
-- another transaction has recorded the fact and not ended yet, this waits
-- for it, and inserts only if that transaction rolls back. ON CONFLICT names
-- no constraint, so the unique constraint on event_id finds a mail too: one
-- that the code of before fact_id recorded, whose envelope comes again.
INSERT INTO notifications (fact_id, event_id, event_type, recipient_email, subject, sent_at)
VALUES (
    sqlc.arg(fact_id)::uuid, sqlc.arg(event_id), sqlc.arg(event_type),
    sqlc.arg(recipient_email), sqlc.arg(subject), sqlc.arg(sent_at)
)
ON CONFLICT DO NOTHING;

-- name: DeleteNotifications :execrows
-- Delete the mails that were sent before the instant, with the addresses
-- that they went to (TPL-0031).
DELETE FROM notifications
WHERE sent_at < sqlc.arg(before)::timestamptz;
