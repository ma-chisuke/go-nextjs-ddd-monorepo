package app

import "slices"

// Actor is who runs a use case: a person, with an id and roles, or the
// process of a context (TPL-0030). Each use case takes it as the field Actor
// of its input. The operations of adapter/http build it from the verified
// token of the request; no use case reads it from a context.Context.
type Actor struct {
	id      string
	process bool
	roles   []string
}

// PersonActor returns the person with the id and the roles as an actor.
func PersonActor(id string, roles []string) Actor {
	return Actor{id: id, roles: roles}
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

// IsProcess reports whether the actor is the process of a context, and not a
// person.
func (a Actor) IsProcess() bool {
	return a.process
}

// HasRole reports whether the actor has the role. A process has none.
func (a Actor) HasRole(role string) bool {
	return slices.Contains(a.roles, role)
}

// RoleStaff is the role of the people who run the rooms. Only staff registers
// a room, and only staff retires one.
const RoleStaff = "staff"

// mayRegisterRoom decides whether the actor may register a room at all: only
// a person with the role staff may. It needs the role alone, so RegisterRoom
// asks it first, before it reads or writes anything (TPL-0030).
func mayRegisterRoom(actor Actor) error {
	if !actor.HasRole(RoleStaff) {
		return newError(KindForbidden, "Registering a room needs the role "+RoleStaff+".")
	}
	return nil
}

// mayRetireRoom decides whether the actor may retire a room at all: only a
// person with the role staff may. It needs the role alone, so RetireRoom asks
// it first, before it reads or writes anything (TPL-0030).
func mayRetireRoom(actor Actor) error {
	if !actor.HasRole(RoleStaff) {
		return newError(KindForbidden, "Retiring a room needs the role "+RoleStaff+".")
	}
	return nil
}
