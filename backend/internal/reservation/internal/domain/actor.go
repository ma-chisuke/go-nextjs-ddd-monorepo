package domain

import "slices"

// RoleStaff is the role of the people who run the rooms. A person with it
// cancels the reservation of another person (Reservation.MayCancel).
const RoleStaff = "staff"

// Actor is who runs a use case: a person, with an id, an email address, and
// roles, or the process of a context (TPL-0030). Each use case takes it as
// the field Actor of its input, and a rule of the domain takes it as a value,
// as it takes the time. The operations of adapter/http build it from the
// verified token of the request; no use case reads it from a
// context.Context.
type Actor struct {
	id      string
	email   string
	process bool
	roles   []string
}

// PersonActor returns the person with the id, the email address, and the
// roles as an actor.
func PersonActor(id, email string, roles []string) Actor {
	return Actor{id: id, email: email, roles: roles}
}

// ProcessActor returns the process of the named context as an actor. A
// process has no roles.
func ProcessActor(context string) Actor {
	return Actor{id: context, process: true}
}

// ID returns the id of the person, or the name of the context whose process
// acts.
func (a Actor) ID() string {
	return a.id
}

// Email returns the email address of the person, or "" for a process, which
// has none.
func (a Actor) Email() string {
	return a.email
}

// IsProcess reports whether the actor is the process of a context, and not a
// person.
func (a Actor) IsProcess() bool {
	return a.process
}

// HasRole reports whether the actor has the role. A process has none.
func (a Actor) HasRole(role string) bool {
	return slices.Contains(a.roles, role)
}
