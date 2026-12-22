// Package facility is the Facility bounded context: rooms and when
// they can be used. See docs/contexts/facility/.
//
// This package wires the context together, and only cmd/facility uses it.
// Other contexts reach Facility through its HTTP API, never through this
// package or its database schema (TPL-0005).
package facility

import (
	"log/slog"
	"net/http"
	"time"

	facilityhttp "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/http"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
)

// Deps is what the context needs from the process that runs it.
type Deps struct {
	// DB connects to the database as the runtime role of Facility: to the
	// writer, and to a reader when the service has one.
	DB *platformpostgres.DB
	// Logger receives the access log, the line of each use case that changes
	// something, and the errors of the context.
	Logger *slog.Logger
	// Now gives the current time.
	Now func() time.Time
	// PublicKeys gives the public keys of each caller that the API document
	// names. The API trusts the tokens of those callers and of no other
	// issuer, and does not start without the keys of each (TPL-0030,
	// TPL-0033).
	PublicKeys apitoken.PublicKeys
}

// NewHandler returns the HTTP handler of the Facility API. Each use case
// that changes something writes the line of who did what (TPL-0035).
func NewHandler(deps Deps) (http.Handler, error) {
	rooms := app.NewRooms(postgres.NewTransactions(deps.DB), deps.Now)
	return facilityhttp.NewHandler(facilityhttp.UseCases{
		RegisterRoom: usecase.Change(deps.Logger, "RegisterRoom", rooms.RegisterRoom,
			func(_ app.RegisterRoomInput, room app.Room) usecase.Changed {
				return usecase.Changed{AggregateID: usecase.ID(room.ID)}
			}),
		GetRoom:   usecase.Read(rooms.GetRoom),
		ListRooms: usecase.Read(rooms.ListRooms),
		RetireRoom: usecase.Change(deps.Logger, "RetireRoom", rooms.RetireRoom,
			func(in app.RetireRoomInput, _ app.Room) usecase.Changed {
				return usecase.Changed{AggregateID: usecase.ID(in.Room)}
			}),
	}, deps.PublicKeys, deps.Logger)
}
