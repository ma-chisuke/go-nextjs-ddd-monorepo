-- The schema of the Notification context: the state that the database must
-- have. pgschema compares it with the database and applies the difference
-- (TPL-0010); sqlc reads it to type the queries (TPL-0011). Names carry no
-- schema: the roles of the context have "notification" as their search path.

-- The mails that Notification sent, and its inbox (TPL-0031): one row for
-- each fact that it handled, unique on the fact id, however often and in
-- whichever version the event of the fact is delivered. fact_id is nullable
-- because it came after the table: a column that is NOT NULL without a
-- default cannot be added to a table that holds rows (TPL-0010). The code
-- writes it. The unique constraint on event_id stays from before fact_id:
-- the code of before relies on it while a deployment replaces that code,
-- and a delivery that comes again carries the same id anyway.
CREATE TABLE notifications (
    id uuid DEFAULT uuidv7() NOT NULL,
    event_id uuid NOT NULL,
    event_type text NOT NULL,
    recipient_email text NOT NULL,
    subject text NOT NULL,
    sent_at timestamptz NOT NULL,
    fact_id uuid,
    CONSTRAINT notifications_pkey PRIMARY KEY (id),
    CONSTRAINT notifications_event_id_key UNIQUE (event_id)
);

-- One mail per fact (TPL-0031). An index, not a constraint, so that it is
-- built without blocking the table that holds rows (TPL-0010).
CREATE UNIQUE INDEX notifications_fact_id_key ON notifications (fact_id);

-- The worker deletes the mails that were sent long ago.
CREATE INDEX notifications_sent_at_idx ON notifications (sent_at);

-- The runtime role reads and writes rows, and nothing else. pgschema manages
-- privileges, so each table states its own.
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE notifications TO notification_runtime;

COMMENT ON TABLE notifications IS 'The mails that Notification sent, one for each fact that it handled: the inbox of Notification (TPL-0031). The worker deletes a row after the number of days that the AsyncAPI document of Notification declares for personal data.';
COMMENT ON COLUMN notifications.id IS 'The id of the notification, a UUID version 7.';
COMMENT ON COLUMN notifications.event_id IS 'The id of the envelope that brought the fact. Unique: an envelope that comes again sends no second mail.';
COMMENT ON COLUMN notifications.event_type IS 'The type of that envelope, such as reservation.ReservationConfirmed.v1, which names the version of the event.';
COMMENT ON COLUMN notifications.recipient_email IS 'The address that the mail went to.';
COMMENT ON COLUMN notifications.subject IS 'The subject of the mail.';
COMMENT ON COLUMN notifications.sent_at IS 'When Notification sent the mail: the time just before it handed the mail to the mail server.';
COMMENT ON COLUMN notifications.fact_id IS 'The id of the fact that the mail reports, the factid of its envelopes. Unique, so a fact that comes again, as the same envelope or as another version of its event, sends no second mail. Null only for a mail recorded before the column existed.';
