# The room is retired

An API answers with this problem, in the form of RFC 9457, together with the HTTP status code 409.

## What it means

The room was retired, and is out of use for good.
The Facility API answers with this problem to a request that would retire the room again: a room is retired once, and keeps the moment of its first retirement, which `retiredAt` of the room holds.
The Reservation API answers with it to a booking of the room, and to a rescheduling of a reservation of the room: a retired room takes no booking, and Reservation cancels the reservations of the room that had not ended at its retirement, moments after it.

## What to do

Nothing for the room itself: it is out of use already.
To book, choose another room; the reservations of the room hold it no more, and no reservation is moved to another room by itself.
To use the room again, register a new room under another name, because the retired room keeps its own.
