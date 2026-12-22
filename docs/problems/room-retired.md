# The room is retired

An API answers with this problem, in the form of RFC 9457, together with the HTTP status code 409.

## What it means

The room was retired already. A room is retired once: the room keeps the moment of its first retirement, which `retiredAt` of the room holds.

## What to do

Nothing: the room is out of use already. To use a room again, register a new room under another name, because the retired room keeps its own.
