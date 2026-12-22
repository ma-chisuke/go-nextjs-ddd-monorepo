// Package facility is the Facility bounded context: rooms and when
// they can be used. See docs/contexts/facility/.
//
// This package wires the adapters, the mapping of its events, the use cases,
// the HTTP handler, and the relay of the outbox together, and only
// cmd/facility uses it. Other contexts reach Facility through its HTTP API
// and its integration events, never through this package or its database
// schema (TPL-0005).
package facility

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/event"
	facilityhttp "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/http"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox"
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
// that changes something writes the line of who did what (TPL-0035), and a
// retirement writes its event to the outbox, with the mapping of
// adapter/event (TPL-0031).
func NewHandler(deps Deps) (http.Handler, error) {
	rooms := app.NewRooms(postgres.NewTransactions(deps.DB), deps.Now).WithMapping(eventadapter.NewMapping())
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

// RelayDeps is what the relay of the outbox of Facility needs from the
// process that runs it.
type RelayDeps struct {
	// Pool connects to the database as the runtime role of Facility.
	Pool *pgxpool.Pool
	// Logger receives each event that the relay publishes, and its errors.
	Logger *slog.Logger
	// Now gives the current time.
	Now func() time.Time
	// Config sets the pace of the relay. Its zero value takes the defaults
	// of package outbox.
	Config outbox.Config
}

// NewRelay returns the relay that publishes the integration events of
// Facility from its outbox to publisher, at least once each (TPL-0013). The
// process runs it with Run.
func NewRelay(deps RelayDeps, publisher outbox.Publisher) *outbox.Relay {
	source := postgres.NewOutbox(deps.Pool, deps.Now, deps.Logger)
	return outbox.NewRelay(source, publisher, deps.Logger, deps.Now, deps.Config)
}
