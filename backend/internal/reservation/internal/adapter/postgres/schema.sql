-- The schema of the Reservation context: the state that the database must
-- have. pgschema compares it with the database and applies the difference
-- (TPL-0010); sqlc reads it to type the queries (TPL-0011). Names carry no
-- schema: the roles of the context have "reservation, extensions" as their
-- search path, and btree_gist lives in "extensions" (db/bootstrap.sql).

-- organizer_id came after the table, so it is the last column. It is
-- nullable for good: a reservation booked before people signed in to book
-- has the address of its organizer alone, and no id (TPL-0030).
CREATE TABLE reservations (
    id uuid DEFAULT uuidv7() NOT NULL,
    room_id uuid NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    attendees integer NOT NULL,
    organizer_email text NOT NULL,
    status text NOT NULL,
    version integer DEFAULT 1 NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    organizer_id text,
    reminded_for timestamptz,
    CONSTRAINT reservations_pkey PRIMARY KEY (id),
    CONSTRAINT reservations_period_check CHECK (starts_at < ends_at),
    CONSTRAINT reservations_attendees_check CHECK (attendees >= 1),
    CONSTRAINT reservations_status_check CHECK (status IN ('confirmed', 'cancelled')),
    CONSTRAINT reservations_version_check CHECK (version >= 1),
    -- Two confirmed reservations of one room never overlap, even when two
    -- requests store them at the same time. A period includes its start and
    -- excludes its end, so one reservation may end when the next starts.
    CONSTRAINT reservations_no_overlap EXCLUDE USING gist (
        room_id WITH =,
        tstzrange(starts_at, ends_at, '[)') WITH &&
    ) WHERE (status = 'confirmed')
);

-- Pages of the list, in the order of (starts_at, id).
CREATE INDEX reservations_starts_at_id_idx ON reservations (starts_at, id);

CREATE TABLE idempotency_keys (
    reservation_id uuid NOT NULL,
    key text NOT NULL,
    fingerprint text NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT idempotency_keys_pkey PRIMARY KEY (reservation_id),
    CONSTRAINT idempotency_keys_key_key UNIQUE (key),
    CONSTRAINT idempotency_keys_reservation_id_fkey FOREIGN KEY (reservation_id) REFERENCES reservations (id)
);

-- The integration events of Reservation, written in the transaction of the
-- change that they report. The relay publishes them, and then marks them
-- (TPL-0013). It publishes the events of one subject in the order of their
-- sequence (TPL-0031). subject and sequence are nullable because they came
-- after the table: a column that is NOT NULL without a default cannot be
-- added to a table that holds rows (TPL-0010). The code writes both.
CREATE TABLE outbox (
    id uuid DEFAULT uuidv7() NOT NULL,
    event_type text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    published_at timestamptz,
    subject text,
    sequence bigint,
    CONSTRAINT outbox_pkey PRIMARY KEY (id)
);

-- The relay takes the events that wait, in the order of their id.
CREATE INDEX outbox_unpublished_id_idx ON outbox (id) WHERE (published_at IS NULL);

-- The relay looks for an earlier event of the same subject that waits.
CREATE INDEX outbox_unpublished_subject_idx ON outbox (subject, sequence, id) WHERE (published_at IS NULL);

-- The relay deletes the events that were published long ago.
CREATE INDEX outbox_published_at_idx ON outbox (published_at) WHERE (published_at IS NOT NULL);

-- The rooms that Facility retired, as Reservation learned from the event
-- facility.RoomRetired.v1: a retired room takes no booking, and no
-- reservation of it is rescheduled. A room has one row at most, which never
-- changes, because a retirement is final.
CREATE TABLE retired_rooms (
    room_id uuid NOT NULL,
    retired_at timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL,
    CONSTRAINT retired_rooms_pkey PRIMARY KEY (room_id)
);

-- The inbox of Reservation (TPL-0031): one row for each fact of another
-- context that it handled, unique on the fact id, however often and in
-- whichever version the event of the fact is delivered.
CREATE TABLE inbox (
    fact_id uuid NOT NULL,
    event_id uuid NOT NULL,
    event_type text NOT NULL,
    handled_at timestamptz NOT NULL,
    CONSTRAINT inbox_pkey PRIMARY KEY (fact_id)
);

-- The usage of each room on each day of UTC that is over: one row for a day
-- and a room on which at least one confirmed reservation of the room starts,
-- which the job summarize-usage writes every night for the days of the week
-- before (TPL-0036). Nothing reads it yet: it is the sample of long work at
-- night, on which a report of how much each room is used would be built. The
-- key starts with the day, because the job writes and deletes the rows of a
-- range of days.
CREATE TABLE room_usage (
    day date NOT NULL,
    room_id uuid NOT NULL,
    reservations integer NOT NULL,
    minutes integer NOT NULL,
    summarized_at timestamptz NOT NULL,
    CONSTRAINT room_usage_pkey PRIMARY KEY (day, room_id),
    CONSTRAINT room_usage_reservations_check CHECK (reservations >= 1),
    CONSTRAINT room_usage_minutes_check CHECK (minutes >= 1)
);

-- The runtime role reads and writes rows, and nothing else. pgschema manages
-- privileges, so each table states its own.
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE reservations TO reservation_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE idempotency_keys TO reservation_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE outbox TO reservation_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE retired_rooms TO reservation_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE inbox TO reservation_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE room_usage TO reservation_runtime;

COMMENT ON TABLE reservations IS 'Reservations of rooms, confirmed and cancelled.';
COMMENT ON COLUMN reservations.id IS 'The id of the reservation, a UUID version 7.';
COMMENT ON COLUMN reservations.room_id IS 'The id of the room in the Facility context. No foreign key: the room lives in another context (TPL-0005).';
COMMENT ON COLUMN reservations.starts_at IS 'When the reservation starts. The period includes this instant.';
COMMENT ON COLUMN reservations.ends_at IS 'When the reservation ends. The period excludes this instant.';
COMMENT ON COLUMN reservations.attendees IS 'How many people attend, the organizer included.';
COMMENT ON COLUMN reservations.organizer_email IS 'The email address of the person who booked the room, at the time of the booking. The mails about the reservation go to it.';
COMMENT ON COLUMN reservations.status IS 'confirmed while the reservation holds the room, cancelled after it was cancelled.';
COMMENT ON COLUMN reservations.version IS 'Counts the changes of the reservation, from 1. A change names the version it read (optimistic locking).';
COMMENT ON COLUMN reservations.created_at IS 'When the room was booked.';
COMMENT ON COLUMN reservations.updated_at IS 'When the reservation last changed.';
COMMENT ON COLUMN reservations.organizer_id IS 'The id of the person who booked the room, as the provider with which people sign in gives it. Null for a reservation booked before people signed in to book, which only staff cancels (TPL-0030).';
COMMENT ON COLUMN reservations.reminded_for IS 'The start of which the organizer was last reminded, by the job remind-organizers (TPL-0036). Null while the organizer was never reminded. A confirmed reservation whose start differs from it, such as one rescheduled since, is due for a reminder again when it starts soon.';

COMMENT ON TABLE idempotency_keys IS 'The Idempotency-Key of each booking, so that a repeated request books nothing new.';
COMMENT ON COLUMN idempotency_keys.reservation_id IS 'The reservation that the request booked. It is the primary key: one key per booking.';
COMMENT ON COLUMN idempotency_keys.key IS 'The key that the client sent. Unique.';
COMMENT ON COLUMN idempotency_keys.fingerprint IS 'The SHA-256 of the content of the request, to tell a repeat from another request with the same key.';
COMMENT ON COLUMN idempotency_keys.created_at IS 'When the key was stored.';

COMMENT ON TABLE outbox IS 'The integration events of Reservation, stored with the change that they report, until the relay has published them and some time after (TPL-0013).';
COMMENT ON COLUMN outbox.id IS 'The id of the event, a UUID version 7, as in its envelope. The relay takes the events that wait in the order of their id, and those of one subject in the order of their sequence.';
COMMENT ON COLUMN outbox.event_type IS 'The CloudEvents type of the event, such as reservation.ReservationConfirmed.v1, for people who read the table.';
COMMENT ON COLUMN outbox.payload IS 'The whole CloudEvents envelope of the event, as the relay publishes it.';
COMMENT ON COLUMN outbox.created_at IS 'When the change that the event reports was stored.';
COMMENT ON COLUMN outbox.published_at IS 'When the relay published the event. Null while the event waits.';
COMMENT ON COLUMN outbox.subject IS 'The subject of the envelope: the id of the reservation that the event is about. The relay publishes no event while an earlier event of its subject waits (TPL-0031). Null only for an event written before the column existed, which waits for no other event and holds up none.';
COMMENT ON COLUMN outbox.sequence IS 'The sequence of the envelope, as a number: the version of the reservation after the change. It orders the events of one subject, and the id orders those with the same sequence.';

COMMENT ON TABLE retired_rooms IS 'The rooms that Facility retired, from its event facility.RoomRetired.v1. A retired room takes no booking, and no reservation of it is rescheduled. The row never changes: a retirement is final.';
COMMENT ON COLUMN retired_rooms.room_id IS 'The id of the room in the Facility context. No foreign key: the room lives in another context (TPL-0005).';
COMMENT ON COLUMN retired_rooms.retired_at IS 'When Facility retired the room, as the event says. The confirmed reservations of the room that ended after it were cancelled with the row.';
COMMENT ON COLUMN retired_rooms.recorded_at IS 'When Reservation recorded the retirement.';

COMMENT ON TABLE inbox IS 'The facts of the events of other contexts that Reservation handled, and of the invocations of its jobs: its inbox (TPL-0031, TPL-0036). A fact is handled in the transaction that records it, so an event or an invocation that comes again changes nothing.';
COMMENT ON COLUMN inbox.fact_id IS 'The id of the fact, the factid of its envelopes. The primary key, so a fact that comes again, as the same envelope or as another version of its event, is handled once. The fact of an invocation of a job is made from the job and the time for which it was scheduled.';
COMMENT ON COLUMN inbox.event_id IS 'The id of the envelope that brought the fact first.';
COMMENT ON COLUMN inbox.event_type IS 'The type of that envelope, such as facility.RoomRetired.v1, which names the version of the event, or reservation.job.remind-organizers for an invocation of that job.';
COMMENT ON COLUMN inbox.handled_at IS 'When Reservation handled the fact. The consumer deletes the fact of an invocation of a job once it is older than job.InvocationRetention, 29 days, when no delivery of the invocation can come any more (TPL-0036); the facts of events stay.';

COMMENT ON TABLE room_usage IS 'The usage of each room on each day of UTC that is over, as the job summarize-usage writes it every night for the days of the week before (TPL-0036): how many confirmed reservations of the room start on the day, and how many minutes they hold the room. A day and a room without a confirmed reservation that starts on it have no row. Nothing reads the table yet.';
COMMENT ON COLUMN room_usage.day IS 'The day, in UTC: Reservation does not keep the time zone of a room, which Facility owns. A reservation counts in the day in which it starts, whole, also when it ends on the next day.';
COMMENT ON COLUMN room_usage.room_id IS 'The id of the room in the Facility context. No foreign key: the room lives in another context (TPL-0005).';
COMMENT ON COLUMN room_usage.reservations IS 'How many confirmed reservations of the room start on the day, one at least.';
COMMENT ON COLUMN room_usage.minutes IS 'How many minutes those reservations hold the room in all.';
COMMENT ON COLUMN room_usage.summarized_at IS 'When the run of the job that wrote the numbers of the row started. A later run that finds the same numbers leaves the row as it is.';
