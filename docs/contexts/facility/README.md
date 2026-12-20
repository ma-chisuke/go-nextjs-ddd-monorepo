# Facility

Facility is responsible for the rooms that people can book: their names, capacities, opening hours, and time zones.
It is not responsible for whether a room is free at a given time, or for who booked it: Reservation is.
The words below are those of the [glossary](glossary.md).

## Kind of subdomain

Supporting. A room is data that someone enters once and others read, under two rules, and nothing here sets the product apart from others.
So Facility is a transaction script (TPL-0003): it has no `domain` package, and its use cases in `internal/app/` check their input and call the queries that sqlc generates, in a function that runs in one transaction (TPL-0032).
The list of rooms reads on a reader of the database when the service has one, so it may lack a room that was registered a moment ago.
If its rules grow, for example opening hours that differ by weekday, the context moves to a domain model like Reservation's.

## Public API

[`contracts/http/facility.openapi.yaml`](../../../contracts/http/facility.openapi.yaml). Other contexts read rooms only through it, never through the database.

| Operation | What it does | Problems of its own |
|---|---|---|
| `POST /rooms` (`registerRoom`) | Registers a room, and answers 201 with its URL in `Location`. Only staff may | [forbidden](../../problems/forbidden.md), [room-name-taken](../../problems/room-name-taken.md), [invalid-opening-hours](../../problems/invalid-opening-hours.md), [unknown-time-zone](../../problems/unknown-time-zone.md) |
| `GET /rooms` (`listRooms`) | Lists the rooms in the order of their names, a page at a time | [invalid-cursor](../../problems/invalid-cursor.md) |
| `GET /rooms/{roomId}` (`getRoom`) | Returns one room | [room-not-found](../../problems/room-not-found.md) |

Every operation can also answer with the problems that every API shares: [unauthenticated](../../problems/unauthenticated.md), [malformed-request](../../problems/malformed-request.md), [validation-error](../../problems/validation-error.md), [unsupported-media-type](../../problems/unsupported-media-type.md), [not-found](../../problems/not-found.md), [method-not-allowed](../../problems/method-not-allowed.md), and [internal-error](../../problems/internal-error.md).
Only the private network reaches the API (TPL-0014), and every operation needs a token that says who calls (TPL-0030). The API trusts the callers that `x-callers` of its document names: web, which speaks for people, and Reservation, whose process asks for rooms (TPL-0033). It holds the public key of each in `API_TOKEN_PUBLIC_KEY_1_<ISSUER>`, and one more in `API_TOKEN_PUBLIC_KEY_2_<ISSUER>` while a key is replaced. It answers any other request, a token of another issuer included, with 401.
Each operation hands its use case the actor that the token names: a person with roles, or the process of Reservation.

## Events

Facility publishes no event and subscribes to none.

## Rules

- Only staff, a person with the role `staff`, registers a room. The use case checks the role before anything else, and the API answers a person without it, and the process of a context, with forbidden (403). Every person, and the process of a context, reads the rooms.
- A room has a name that no other room has.
- Its capacity is a whole number from 1 to 1000.
- Its opening time is earlier than its closing time, so no room is open across midnight.
- Its time zone is an IANA time zone, in which its opening and closing times are read.

The database holds the first three rules as constraints of `rooms` as well. Only the use case checks the time zone.

## What Facility needs from other contexts

Nothing.

## Screens

The frontend shows rooms with the feature `frontend/src/features/facility/`, which calls this API from the server of Next.js only (TPL-0014).

| Page | What it shows | Operations |
|---|---|---|
| `/` | The rooms, in the order of their names, each with a link to its page; for staff, a link to register a room | `listRooms`, one page of up to 100 rooms |
| `/rooms/new` | The form that registers a room, for staff; anyone else reads that registering a room needs the role staff. The time zone is a choice from the zones that the server of Next.js knows | `registerRoom` |
| `/rooms/{roomId}` | The name, the capacity, the opening hours, and the time zone of the room, above the reservations of Reservation | `getRoom` |

- The screens read the roles of the person who signed in from the session (`currentPerson()`), and the rule from `registration.ts`; the API decides all the same. A refusal of the API, forbidden, shows the words with which the page explains why it has no form.
- The form shows room-name-taken as a notice about the name, invalid-opening-hours at the closing time, and unknown-time-zone at the time zone (`registration.ts`). Any other problem shows its title and detail as they are.
- A room that does not exist shows the page of `frontend/src/app/rooms/[roomId]/not-found.tsx`.
