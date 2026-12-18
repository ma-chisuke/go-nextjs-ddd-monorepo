package app

import "slices"

// Actor is who runs a use case: a person, with an id and roles, or the
// process of a context (TPL-0030). Each use case takes it as the field Actor
// of its input. Notification has no API, so the process of Notification runs
// every use case: the handler of adapter/event builds that actor for the
// events, and module.go for the deletion of old mails. No use case reads it
// from a context.Context.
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
