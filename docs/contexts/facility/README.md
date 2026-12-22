# Facility

Facility is responsible for the rooms that people can book: their names, capacities, opening hours, and time zones, and the retirement of a room that is no longer in use.
It is not responsible for whether a room is free at a given time, or for who booked it: Reservation is.
The words below are those of the [glossary](glossary.md).

## Kind of subdomain

Supporting. A room is data that someone enters once, retires at most once, and others read, under a few rules, and nothing here sets the product apart from others.
So Facility is a transaction script (TPL-0003): it has no `domain` package, and its use cases in `internal/app/` check their input and call the queries that sqlc generates, in a function that runs in one transaction (TPL-0032).
The list of rooms reads on a reader of the database when the service has one, so it may lack a room that was registered a moment ago.
If its rules grow, for example opening hours that differ by weekday, the context moves to a domain model like Reservation's.

## Public API

[`contracts/http/facility.openapi.yaml`](../../../contracts/http/facility.openapi.yaml). Other contexts read rooms only through it, never through the database.

| Operation | What it does | Problems of its own |
|---|---|---|
| `POST /rooms` (`registerRoom`) | Registers a room, and answers 201 with its URL in `Location`. Only staff may | [forbidden](../../problems/forbidden.md), [room-name-taken](../../problems/room-name-taken.md), [invalid-opening-hours](../../problems/invalid-opening-hours.md), [unknown-time-zone](../../problems/unknown-time-zone.md) |
| `GET /rooms` (`listRooms`) | Lists the rooms in use in the order of their names, a page at a time. A retired room is in no page | [invalid-cursor](../../problems/invalid-cursor.md) |
| `GET /rooms/{roomId}` (`getRoom`) | Returns one room, a retired one too, with the moment of its retirement in `retiredAt` | [room-not-found](../../problems/room-not-found.md) |
| `POST /rooms/{roomId}/retirement` (`retireRoom`) | Retires a room, and answers 200 with the room. Only staff may | [forbidden](../../problems/forbidden.md), [room-not-found](../../problems/room-not-found.md), [room-retired](../../problems/room-retired.md), [too-many-conflicts](../../problems/too-many-conflicts.md) |

Every operation can also answer with the problems that every API shares: [unauthenticated](../../problems/unauthenticated.md), [malformed-request](../../problems/malformed-request.md), [validation-error](../../problems/validation-error.md), [unsupported-media-type](../../problems/unsupported-media-type.md), [not-found](../../problems/not-found.md), [method-not-allowed](../../problems/method-not-allowed.md), and [internal-error](../../problems/internal-error.md).
Only the private network reaches the API (TPL-0014), and every operation needs a token that says who calls (TPL-0030). The API trusts the callers that `x-callers` of its document names: web, which speaks for people, and Reservation, whose process asks for rooms (TPL-0033). It holds the public key of each in `API_TOKEN_PUBLIC_KEY_1_<ISSUER>`, and one more in `API_TOKEN_PUBLIC_KEY_2_<ISSUER>` while a key is replaced. It answers any other request, a token of another issuer included, with 401.
Each operation hands its use case the actor that the token names: a person with roles, or the process of Reservation.

## Events

Facility publishes one event, `facility.RoomRetired.v1`, when a room is retired, and subscribes to none.
Its contract is [`contracts/events/facility.asyncapi.yaml`](../../../contracts/events/facility.asyncapi.yaml), and the JSON Schema of its data is [`contracts/events/facility/RoomRetired.v1.json`](../../../contracts/events/facility/RoomRetired.v1.json): the id of the room and the moment of its retirement, and no personal data.
The subject of the event is the room, and its sequence is the version of the room after the retirement: the column `version` of `rooms` is 1 when a room is registered, and one more with each change.

Facility has no domain layer, so the use case names the fact, `RoomRetired`, and the mapping of `internal/adapter/event/` turns it into the envelope (TPL-0031).
The store of `internal/adapter/postgres/` writes the event to the outbox of Facility, the table `outbox`, in the transaction of the retirement, and the relay, `facility relay`, publishes it to the event bus afterwards (TPL-0013).
A room is retired once, so a room has one such event, and a retirement that is refused publishes none.
Reservation receives the event: it cancels the reservations of the room that have not ended, and refuses the room a booking from then on ([Reservation](../reservation/README.md#events)).

- The relay runs as a process of its own, `facility relay`: the command of Facility with the argument `relay`, from the image of the API, in the form of the relay of Reservation (TPL-0014). It publishes to the EventBridge bus that `EVENT_BUS_NAME` names, through `platform/awsevents`, and refuses to start when that bus does not exist. `NewRelay` in `module.go` builds it.
- Delivery is at least once, so a consumer records the `factid` of each event that it handled (TPL-0013).
- The relay deletes a published event from the outbox after a retention period, seven days by default.

## Rules

- Only staff, a person with the role `staff`, registers a room, and only staff retires one. The use case checks the role before anything else, and the API answers a person without it, and the process of a context, with forbidden (403). Every person, and the process of a context, reads the rooms.
- A room has a name that no other room has. A retired room keeps its name, so no new room takes the name of a retired room.
- A room is retired once, and the retirement cannot be undone. A second retirement is refused with room-retired (409), and the room keeps the moment of its first retirement. A retired room is in no list of rooms, and its own page still shows it, because the reservations of the past name it.
- Its capacity is a whole number from 1 to 1000.
- Its opening time is earlier than its closing time, so no room is open across midnight.
- Its time zone is an IANA time zone, in which its opening and closing times are read.

The database holds the name, the capacity, and the opening hours as constraints of `rooms` as well: the unique constraint of the name holds the names of the retired rooms too, so a retirement changes no constraint and no index. The statement that retires a room changes only a room in use, so of two retirements at the same moment, the second finds the room retired. Only the use case checks the time zone.

## What Facility needs from other contexts

Nothing.

## Screens

The frontend shows rooms with the feature `frontend/src/features/facility/`, which calls this API from the server of Next.js only (TPL-0014).

| Page | What it shows | Operations |
|---|---|---|
| `/` | The rooms, in the order of their names, each with a link to its page; for staff, a link to register a room | `listRooms`, one page of up to 100 rooms |
| `/rooms/new` | The form that registers a room, for staff; anyone else reads that registering a room needs the role staff. The time zone is a choice from the zones that the server of Next.js knows | `registerRoom` |
| `/rooms/{roomId}` | The name, the capacity, the opening hours, and the time zone of the room, and, for a retired room, when it was retired, above the reservations of Reservation; for staff, under them, a link that retires the room | `getRoom`, `retireRoom` |

- The screens read the roles of the person who signed in from the session (`currentPerson()`), and the rule from `registration.ts` and `retirement.ts`; the API decides all the same. A refusal of the API, forbidden, shows the words with which the page explains why it has no form, and a form sent after the session ended goes to sign in first.
- The form shows room-name-taken as a notice about the name, invalid-opening-hours at the closing time, and unknown-time-zone at the time zone (`registration.ts`). Any other problem shows its title and detail as they are.
- A room that does not exist shows the page of `frontend/src/app/rooms/[roomId]/not-found.tsx`.
- Staff retire a room in two steps, and neither needs a script. The link "Retire this room" opens the page again at `?retire=1`, which says what a retirement does, with a button that sends it and a link that keeps the room. Anyone else gets no link, and at `?retire=1` reads that retiring a room needs the role staff. After the retirement, the page of the room follows.
- A retired room leaves the list of `/`. Its page says when the room was retired, in the time zone of the room, and still shows its reservations on the chosen date; the screens of Reservation offer no form that books it.
- A retirement of a room that somebody retired after the page was read gets room-retired. The page shows it in words of its own, and shows the room as it is now (`retirement.ts`).
