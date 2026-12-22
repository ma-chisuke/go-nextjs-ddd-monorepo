package arch

import (
	"strconv"
	"testing"
)

// bookingTx declares the port of the transactions of booking, with the stores
// that its functions receive. The stores reach the repository of book.go,
// and a reader that an interface of the stores embeds. It declares the input
// of Holds.Hold too.
var bookingTx = `package app

import (
	"context"

	"` + imp(bookingDomain+"/actor") + `"
)

// HoldInput is what Holds.Hold needs.
type HoldInput struct {
	Actor actor.Actor
	Room  string
}

// Transactions runs the database work of a use case in one transaction.
type Transactions interface {
	Run(ctx context.Context, fn func(Stores) error, opts ...func(*Options)) error
	ReadStale(ctx context.Context, fn func(*ReadStores) error) error
	HandleFact(ctx context.Context, fact string, fn func(*FactStores) error) (bool, error)
}

// FactStores are the stores of a transaction that handles a fact.
type FactStores struct {
	Bookings Repository
}

// Options are not stores, though a variadic function takes them.
type Options struct{}

// Stores are the stores of one transaction.
type Stores struct {
	Bookings Repository
	Events   EventStore
}

// ReadStores are the stores of a transaction that reads.
type ReadStores struct {
	Bookings Reader
}

// Reader reads bookings.
type Reader interface {
	Count(ctx context.Context) (int, error)
}

// EventStore keeps events, and reads like a Reader.
type EventStore interface {
	Reader
	Add(ctx context.Context) error
}

// Mapping turns events into messages; it is a port, as any interface of app.
type Mapping interface {
	Messages() []string
}
`

// holds returns a use case of booking over the port of the transactions,
// whose method Hold has the given body. The use case holds the port of the
// transactions, the port Catalog, a mapping, and a function that tells the
// time, which is no port. The body starts on line holdLine.
func holds(body string) string {
	return `package app

import (
	"context"
	"time"

	"` + imp(bookingDomain) + `"
)

// Holds holds rooms.
type Holds struct {
	tx      Transactions
	catalog Catalog
	mapping Mapping
	now     func() time.Time
}

// Hold holds a room.
func (h *Holds) Hold(ctx context.Context, in HoldInput) error {
	room := in.Room
` + body + `}

// capacity asks the catalog for the capacity of the room.
func (h *Holds) capacity(ctx context.Context, room string) int {
	n, _ := h.catalog.Capacity(ctx, room)
	return n
}

// save stores a booking.
func save(ctx context.Context, st Stores) error {
	return st.Bookings.Save(ctx, domain.Booking{})
}

var _ = save
`
}

// holdLine is the line of the first statement of Hold in holds.go.
const holdLine = 21

// holdsAt returns the place of the line of Hold at the offset from its first
// statement.
func holdsAt(offset int) string {
	return bookingApp + "/holds.go:" + strconv.Itoa(holdLine+offset)
}

// withHolds adds the port of the transactions and a use case over it, which
// module.go hands to the package usecase.
func withHolds(body string) change {
	return all(put(bookingApp+"/tx.go", bookingTx), put(bookingApp+"/holds.go", holds(body)), wired("booking", "(*app.Holds).Hold"))
}

// catalogTx is a transaction script of catalog, a context without a domain
// layer, whose port of transactions hands its function the generated
// queries. The function of Send uses the port sender on line 28.
const catalogTx = `package app

import (
	"context"

	"` + mod + `/internal/catalog/internal/adapter/postgres"
)

// transactions runs a transaction script.
type transactions interface {
	Run(ctx context.Context, fn func(*postgres.Queries) error) error
}

// sender sends mails.
type sender interface {
	Send(ctx context.Context) error
}

// notices sends notices.
type notices struct {
	tx     transactions
	mailer sender
}

// Send sends a notice.
func (n *notices) Send(ctx context.Context) error {
	return n.tx.Run(ctx, func(q *postgres.Queries) error {
		return n.mailer.Send(ctx)
	})
}
`

func TestCheckTransactions(t *testing.T) {
	runCases(t, []testCase{
		// arch/transaction-port
		{
			name: "transaction-port fires on a port in a field of the use case, in a function of Run",
			change: withHolds("\treturn h.tx.Run(ctx, func(st Stores) error {\n" +
				"\t\tif n, err := h.catalog.Capacity(ctx, room); err != nil || n == 0 {\n\t\t\treturn err\n\t\t}\n" +
				"\t\treturn st.Bookings.Save(ctx, domain.Booking{Room: room})\n\t})\n"),
			want: []string{holdsAt(1) + ": [arch/transaction-port]"},
		},
		{
			name: "transaction-port fires in a function of ReadStale, which takes a pointer",
			change: withHolds("\treturn h.tx.ReadStale(ctx, func(st *ReadStores) error {\n" +
				"\t\t_ = h.mapping.Messages()\n\t\t_, err := st.Bookings.Count(ctx)\n\t\treturn err\n\t})\n"),
			want: []string{holdsAt(1) + ": [arch/transaction-port]"},
		},
		{
			name: "transaction-port fires in a function of HandleFact, which takes the fact before the function",
			change: withHolds("\t_, err := h.tx.HandleFact(ctx, room, func(st *FactStores) error {\n" +
				"\t\t_ = h.mapping.Messages()\n\t\treturn st.Bookings.Save(ctx, domain.Booking{})\n\t})\n\treturn err\n"),
			want: []string{holdsAt(1) + ": [arch/transaction-port]"},
		},
		{
			name: "transaction-port fires on a port that the use case declares, or hands on, or takes as a method value",
			change: withHolds("\tc := h.catalog\n\tvar m Mapping = h.mapping\n" +
				"\treturn h.tx.Run(ctx, func(st Stores) error {\n" +
				"\t\t_, _ = c.Capacity(ctx, room)\n\t\t_ = m.Messages\n\t\tlook(h.catalog)\n\t\treturn nil\n\t})\n" +
				"}\n\nfunc look(Catalog) {\n"),
			want: []string{
				holdsAt(3) + ": [arch/transaction-port]",
				holdsAt(4) + ": [arch/transaction-port]",
				holdsAt(5) + ": [arch/transaction-port]",
			},
		},
		{
			name: "transaction-port fires on a parameter, and on a port in a function inside the function",
			change: withHolds("\treturn nil\n}\n\n" +
				"func hold(ctx context.Context, tx Transactions, catalog Catalog) error {\n" +
				"\treturn tx.Run(ctx, func(st Stores) error {\n" +
				"\t\tdefer func() { _, _ = catalog.Capacity(ctx, \"a\") }()\n\t\treturn nil\n\t})\n"),
			want: []string{holdsAt(5) + ": [arch/transaction-port]"},
		},
		{
			name: "transaction-port fires on a function of a transaction that a helper of the use case runs",
			change: withHolds("\treturn inTransaction(ctx, h.tx, func(st Stores) (int, error) {\n" +
				"\t\treturn h.catalog.Capacity(ctx, room)\n\t})\n}\n\n" +
				"func inTransaction(ctx context.Context, tx Transactions, fn func(Stores) (int, error)) error {\n" +
				"\treturn tx.Run(ctx, func(st Stores) error {\n\t\t_, err := fn(st)\n\t\treturn err\n\t})\n"),
			want: []string{holdsAt(1) + ": [arch/transaction-port]"},
		},
		{
			name: "transaction-port fires on a declared function or method that a use case hands to a transaction",
			change: withHolds("\tif err := h.tx.Run(ctx, h.hold); err != nil {\n\t\treturn err\n\t}\n" +
				"\treturn h.tx.Run(ctx, record)\n}\n\n" +
				"func (h *Holds) hold(st Stores) error {\n\t_ = h.mapping.Messages()\n\treturn nil\n}\n\n" +
				"var clock Catalog\n\n" +
				"func record(st Stores) error {\n\t_, err := clock.Capacity(context.Background(), \"a\")\n\treturn err\n"),
			want: []string{holdsAt(7) + ": [arch/transaction-port]", holdsAt(14) + ": [arch/transaction-port]"},
		},
		{
			name: "transaction-port fires on a port of platform, in a struct that the use case embeds",
			change: all(
				put(platformClock+"/source.go", "package clock\n\nimport \"time\"\n\n// Source tells the time.\n"+
					"type Source interface {\n\tNow() time.Time\n}\n"),
				put(bookingApp+"/deps.go", "package app\n\nimport \""+imp(platformClock)+"\"\n\n"+
					"type deps struct {\n\tclock clock.Source\n}\n\ntype late struct {\n\tdeps\n\ttx Transactions\n}\n"),
				withHolds("\tl := &late{}\n\treturn l.tx.Run(ctx, func(st Stores) error {\n\t\t_ = l.clock.Now()\n\t\treturn nil\n\t})\n"),
			),
			want: []string{holdsAt(2) + ": [arch/transaction-port]"},
		},
		{
			name:   "transaction-port fires in a context without a domain layer, whose function receives the queries",
			change: put(catalogApp+"/tx.go", catalogTx),
			want:   []string{catalogApp + "/tx.go:28: [arch/transaction-port]"},
		},
		{
			name: "transaction-port passes the stores, their fields, and what they embed",
			change: withHolds("\treturn h.tx.Run(ctx, func(st Stores) error {\n" +
				"\t\tr := st.Events\n\t\tvar reader Reader = st.Events\n\t\t_, _ = r.Count(ctx)\n\t\t_, _ = reader.Count(ctx)\n" +
				"\t\tif err := save(ctx, st); err != nil {\n\t\t\treturn err\n\t\t}\n" +
				"\t\treturn st.Bookings.Save(ctx, domain.Booking{Room: room})\n\t})\n"),
		},
		{
			name: "transaction-port passes a port that the use case asks before Run, and one behind a helper",
			change: withHolds("\tn, err := h.catalog.Capacity(ctx, room)\n\tif err != nil {\n\t\treturn err\n\t}\n" +
				"\treturn h.tx.Run(ctx, func(st Stores) error {\n" +
				"\t\tif n < h.capacity(ctx, room) {\n\t\t\treturn nil\n\t\t}\n\t\t_ = h.now()\n" +
				"\t\treturn st.Bookings.Save(ctx, domain.Booking{Room: room})\n\t})\n"),
		},
		{
			name: "transaction-port passes a function that takes no stores, such as the act of an inbox, or options",
			change: withHolds("\tsend := func(ctx context.Context) error {\n\t\t_, err := h.catalog.Capacity(ctx, room)\n\t\treturn err\n\t}\n" +
				"\topt := func(*Options) { _ = h.mapping.Messages() }\n" +
				"\tif err := h.tx.Run(ctx, save, opt); err != nil {\n\t\treturn err\n\t}\n" +
				"\treturn send(ctx)\n"),
		},
		{
			name: "transaction-port passes an interface of the domain, and a name that the function declares twice",
			change: all(
				put(bookingDomain+"/event.go", "package domain\n\n// Event is something that happened.\ntype Event interface {\n\tName() string\n}\n"),
				edit(bookingGlossary, "| `New` |", "| `Event` | event | Something that happened. |\n| `New` |"),
				edit(bookingJA, "| `New` |", "| `Event` | 出来事 | 起きたこと。 |\n| `New` |"),
				withHolds("\tvar first domain.Event\n\tvar c Catalog = h.catalog\n\t_ = c\n"+
					"\treturn h.tx.Run(ctx, func(st Stores) error {\n\t\t_ = first.Name()\n"+
					"\t\tfor _, c := range []string{room} {\n\t\t\t_ = c\n\t\t}\n\t\treturn nil\n\t})\n"),
			),
		},
		{
			name: "transaction-port passes a test, and a context whose app declares no port of transactions",
			change: all(
				withHolds("\treturn nil\n"),
				put(bookingApp+"/holds_test.go", "package app\n\nimport \"context\"\n\n"+
					"func hold(ctx context.Context, h *Holds) error {\n"+
					"\treturn h.tx.Run(ctx, func(st Stores) error {\n\t\t_, err := h.catalog.Capacity(ctx, \"a\")\n\t\treturn err\n\t})\n}\n"),
				put(catalogApp+"/run.go", "package app\n\nimport \"context\"\n\n"+
					"type sender interface {\n\tSend(ctx context.Context) error\n}\n\n"+
					"func run(ctx context.Context, m sender, fn func(func(Rooms) error) error) error {\n"+
					"\treturn fn(func(Rooms) error { return m.Send(ctx) })\n}\n"),
			),
		},

		// arch/transaction-nested
		{
			name: "transaction-nested fires on Run or ReadStale inside a function of a transaction",
			change: withHolds("\treturn h.tx.Run(ctx, func(st Stores) error {\n" +
				"\t\treturn h.tx.ReadStale(ctx, func(*ReadStores) error {\n" +
				"\t\t\treturn h.tx.Run(ctx, save2)\n\t\t})\n\t})\n}\n\nfunc save2(Stores) error {\n\treturn nil\n"),
			want: []string{holdsAt(1) + ": [arch/transaction-nested]", holdsAt(2) + ": [arch/transaction-nested]"},
		},
		{
			name: "transaction-nested fires on the port of the transactions handed to a helper inside the function",
			change: withHolds("\ttx := h.tx\n\treturn tx.Run(ctx, func(st Stores) error {\n" +
				"\t\treturn twice(ctx, tx)\n\t})\n}\n\n" +
				"func twice(ctx context.Context, tx Transactions) error {\n\treturn tx.Run(ctx, save)\n"),
			want: []string{holdsAt(2) + ": [arch/transaction-nested]"},
		},
		{
			name: "transaction-nested passes two transactions one after the other",
			change: withHolds("\tif err := h.tx.Run(ctx, save); err != nil {\n\t\treturn err\n\t}\n" +
				"\treturn h.tx.ReadStale(ctx, func(st *ReadStores) error {\n\t\t_, err := st.Bookings.Count(ctx)\n\t\treturn err\n\t})\n"),
		},
	})
}
