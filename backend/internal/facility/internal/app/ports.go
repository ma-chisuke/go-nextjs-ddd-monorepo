package app

import (
	"context"
	"errors"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
)

// Transactions runs the database work of a use case as a function in one
// transaction (TPL-0032). Facility has no domain layer, so the function
// receives the generated queries of that transaction (TPL-0003), and nothing
// else reaches the database.
type Transactions interface {
	// Run runs fn with the queries of one transaction on the writer, and
	// commits when fn returns nil. When fn returns an error, Run rolls back
	// and returns it. After a conflict with another transaction, Run runs fn
	// again from its start, three times at most, and then returns
	// postgres.ErrTooManyConflicts. A broken constraint, such as a name that
	// another room has, is no conflict: fn does not run again.
	//
	// So fn touches the database alone, and gives its result back through
	// variables that each run sets anew.
	Run(ctx context.Context, fn func(postgres.Querier) error) error
	// ReadStale runs fn with the queries that only read, in one read-only
	// transaction, on a reader of the database when the service has one.
	// What fn reads may lack the changes of the last moments, so a use case
	// reads there only where that does no harm, and never what a person has
	// just changed.
	ReadStale(ctx context.Context, fn func(postgres.Reads) error) error
}

var _ Transactions = (*postgres.Transactions)(nil)

// Version counts the changes of a room: 1 when it was registered, and one
// more with each change, such as its retirement. The events about a room
// carry it as their sequence, so that a consumer tells their order (TPL-0031).
type Version int

// EventMapping turns the facts of a change of a room into the integration
// events that publish it: the envelopes of the published contract of
// Facility, whose shape app does not know (TPL-0031). adapter/event
// implements it.
type EventMapping interface {
	// Envelopes returns the envelopes that publish the facts of one change
	// of a room, which brought it to version: the version that the statement
	// of the change returned in its transaction, which every envelope
	// carries as its sequence.
	//
	// A fact may have no envelope, when it stays inside the context, or
	// several, such as two versions of one event while its consumers move
	// from one to the other. The envelopes of one fact carry the same fact
	// id. Envelopes returns an error for a fact that the mapping has no case
	// for: the function of the change then fails, and stores nothing.
	Envelopes(events []Event, version Version) ([]event.Envelope, error)
}

// conflicts turns a conflict that outlasted every run into the business
// error of its own, which tells the client to send the request again. Any
// other error passes through.
func conflicts(err error) error {
	if errors.Is(err, postgres.ErrTooManyConflicts) {
		return newError(KindTooManyConflicts, "other changes of the same data came in between on every try; send the request again")
	}
	return err
}
