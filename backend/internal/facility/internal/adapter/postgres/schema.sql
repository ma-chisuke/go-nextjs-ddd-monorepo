-- The schema of the Facility context: the state that the database must have.
-- pgschema compares it with the database and applies the difference
-- (TPL-0010); sqlc reads it to type the queries (TPL-0011). Names carry no
-- schema: the roles of the context have "facility" as their search path.

-- retired_at and version came after the table, so they are the last columns.
-- A retired room keeps its row and its name: rooms_name_key holds the names
-- of the retired rooms too, so no new room takes one of them. version counts
-- the changes of a room, and is the sequence of the events about it
-- (TPL-0031); its default gives the rows of before it existed version 1.
CREATE TABLE rooms (
    id uuid DEFAULT uuidv7() NOT NULL,
    name text NOT NULL,
    capacity integer NOT NULL,
    open_from time NOT NULL,
    open_until time NOT NULL,
    time_zone text NOT NULL,
    created_at timestamptz NOT NULL,
    retired_at timestamptz,
    version integer DEFAULT 1 NOT NULL,
    CONSTRAINT rooms_pkey PRIMARY KEY (id),
    CONSTRAINT rooms_name_key UNIQUE (name),
    CONSTRAINT rooms_capacity_check CHECK (capacity >= 1 AND capacity <= 1000),
    CONSTRAINT rooms_open_hours_check CHECK (open_from < open_until)
);

-- The integration events of Facility, written in the transaction of the
-- change that they report. The relay publishes them, and then marks them
-- (TPL-0013). It publishes the events of one subject in the order of their
-- sequence (TPL-0031).
CREATE TABLE outbox (
    id uuid DEFAULT uuidv7() NOT NULL,
    event_type text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    published_at timestamptz,
    subject text NOT NULL,
    sequence bigint NOT NULL,
    CONSTRAINT outbox_pkey PRIMARY KEY (id)
);

-- The relay takes the events that wait, in the order of their id.
CREATE INDEX outbox_unpublished_id_idx ON outbox (id) WHERE (published_at IS NULL);

-- The relay looks for an earlier event of the same subject that waits.
CREATE INDEX outbox_unpublished_subject_idx ON outbox (subject, sequence, id) WHERE (published_at IS NULL);

-- The relay deletes the events that were published long ago.
CREATE INDEX outbox_published_at_idx ON outbox (published_at) WHERE (published_at IS NOT NULL);

-- The runtime role reads and writes rows, and nothing else. pgschema manages
-- privileges, so each table states its own.
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE rooms TO facility_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE outbox TO facility_runtime;

COMMENT ON TABLE rooms IS 'The rooms: those in use, which can be booked, and those that were retired.';
COMMENT ON COLUMN rooms.id IS 'The id of the room, a UUID version 7.';
COMMENT ON COLUMN rooms.name IS 'The name that people use for the room. Unique, among the retired rooms too.';
COMMENT ON COLUMN rooms.capacity IS 'The largest number of people the room holds.';
COMMENT ON COLUMN rooms.open_from IS 'The time of day from which the room can be used, in time_zone.';
COMMENT ON COLUMN rooms.open_until IS 'The time of day until which the room can be used, in time_zone.';
COMMENT ON COLUMN rooms.time_zone IS 'The IANA time zone in which open_from and open_until are read.';
COMMENT ON COLUMN rooms.created_at IS 'When the room was registered.';
COMMENT ON COLUMN rooms.retired_at IS 'When the room was retired, after which it is out of use for good. Null for a room in use. A room is retired once, and keeps the moment.';
COMMENT ON COLUMN rooms.version IS 'The version of the room: 1 when it was registered, and one more with each change, such as its retirement. The events about the room carry it as their sequence (TPL-0031).';

COMMENT ON TABLE outbox IS 'The integration events of Facility, stored with the change that they report, until the relay has published them and some time after (TPL-0013).';
COMMENT ON COLUMN outbox.id IS 'The id of the event, a UUID version 7, as in its envelope. The relay takes the events that wait in the order of their id, and those of one subject in the order of their sequence.';
COMMENT ON COLUMN outbox.event_type IS 'The CloudEvents type of the event, such as facility.RoomRetired.v1, for people who read the table.';
COMMENT ON COLUMN outbox.payload IS 'The whole CloudEvents envelope of the event, as the relay publishes it.';
COMMENT ON COLUMN outbox.created_at IS 'When the change that the event reports was stored.';
COMMENT ON COLUMN outbox.published_at IS 'When the relay published the event. Null while the event waits.';
COMMENT ON COLUMN outbox.subject IS 'The subject of the envelope: the id of the room that the event is about. The relay publishes no event while an earlier event of its subject waits (TPL-0031).';
COMMENT ON COLUMN outbox.sequence IS 'The sequence of the envelope, as a number: the version of the room after the change. It orders the events of one subject, and the id orders those with the same sequence.';
