# The caller is not the organizer of the reservation

An API answers with this problem, in the form of RFC 9457, together with the HTTP status code 403.

## What it means

The request asks to change a reservation, and the caller may not change that reservation.
Only the organizer of a reservation, the person who booked it, reschedules it.
The organizer cancels it, and so does a person with the role `staff`, also when another person booked it.
The process of a context changes no reservation.
A reservation that was booked before people signed in to book has no organizer id: no one reschedules it, and only staff cancels it.
The API checks this as soon as it has found the reservation, before the version in `If-Match` and the state of the reservation, so the problem tells the caller no more about the reservation than reading it does.

## What to do

Sending the request again changes nothing.
Ask the organizer of the reservation to change it, or, to cancel it, a person with the role `staff`.
A person who needs the role asks for it at the provider with which they sign in, and signs in again: the roles of a person change only at a new sign-in.
