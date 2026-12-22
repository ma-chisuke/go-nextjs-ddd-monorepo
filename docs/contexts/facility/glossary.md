# Glossary of Facility

The words of the Facility context, and the identifiers that stand for them in the code.
Facility has no domain layer (TPL-0003), so the identifiers belong to its `app` package, `backend/internal/facility/internal/app`.
`make check` fails when an exported type of that package has no row, or when a row names something that the package does not export (`lint-arch`).

| Identifier | Term | Meaning |
|---|---|---|
| `Room` | room | A room that people can book, or a retired room. Facility registers rooms and retires them, and other contexts read them through its API. |
| `Room.Name` | name | The name that people use for a room. No two rooms have the same name, and a retired room keeps its name. |
| `Room.Capacity` | capacity | The largest number of people that a room holds, from 1 to 1000. |
| `Room.OpenFrom` | opening time | The time of day from which a room can be used. |
| `Room.OpenUntil` | closing time | The time of day until which a room can be used. It is later than the opening time, so no room is open across midnight. |
| `Room.TimeZone` | time zone | The IANA time zone, such as `Asia/Tokyo`, in which the opening time and the closing time of a room are read. |
| `Room.RetiredAt` | retired room | A room that is out of use for good: no list of rooms holds it, and it can still be read, with the moment of its retirement. A room in use has no such moment. |
| `TimeOfDay` | time of day | A time on a 24-hour clock, in hours and minutes, without a date. |
| `Rooms` | room use cases | The use cases about rooms: register a room, get one room, list the rooms, and retire a room. |
| `Rooms.RegisterRoom` | register a room | Add a room, with its name, its capacity, its opening and closing times, and its time zone. Only staff registers a room. |
| `RegisterRoomInput` | room registration | What the registration of a room needs, with the actor who registers it. |
| `GetRoomInput` | room lookup | What getting one room needs: the actor who asks, and the id of the room. |
| `ListRoomsInput` | room listing | What listing the rooms in use needs: the actor who asks, the size of the page, and where the page starts. |
| `Rooms.RetireRoom` | retire a room | Take a room out of use for good, at the current time. A room is retired once, and keeps the moment and its name. Only staff retires a room. |
| `RetireRoomInput` | room retirement | What the retirement of a room needs: the actor who retires it, and the id of the room. |
| `Event` | fact | Something that happened to a room, which other contexts may act on. Facility publishes each fact as an integration event. |
| `RoomRetired` | room retired | A room was retired, at the moment of its retirement, and is out of use for good. |
| `Version` | version of a room | The count of the changes of a room: 1 when it was registered, and one more with each change, such as its retirement. Its events carry it, so that their order can be told. |
| `EventMapping` | publishing of facts | What turns the facts of a change of a room into the integration events that other contexts read. |
| `Error` | business error | The error of a request that Facility understood, but that a rule of Facility rejects. |
| `Kind` | kind of business error | The rule that rejected a request. The API answers each kind with a problem of its own. |
| `Actor` | actor | Who runs a use case: a person who signed in, with an id and roles, or the process of a context, such as Reservation when it asks for a room. |
| `RoleStaff` | staff | The role of the people who run the rooms. Only staff registers a room or retires one; every person, and the process of a context, reads the rooms. |
| `Transactions` | transactions | What runs the work of a use case on the database as one transaction, and runs it again when another request changed the same data at the same moment. A list of rooms may lack a room that was registered a moment ago. |
