package arch

import (
	"strings"
	"testing"
)

func TestLocate(t *testing.T) {
	tests := []struct {
		rel  string
		want location
	}{
		{rel: "", want: location{area: areaOutside}},
		{rel: "cmd", want: location{area: areaOutside}},
		{rel: "report", want: location{area: areaOutside}},
		{rel: "cmd/facility", want: location{area: areaCmd, context: "facility"}},
		{rel: "cmd/facility/worker", want: location{area: areaCmd, context: "facility"}},
		{rel: "internal/platform", want: location{area: areaPlatform}},
		{rel: "internal/platform/httpserver", want: location{area: areaPlatform}},
		{rel: "internal/facility", want: location{area: areaContext, context: "facility", layer: layerRoot}},
		{rel: "internal/facility/export", want: location{area: areaContext, context: "facility"}},
		{rel: "internal/facility/internal", want: location{area: areaContext, context: "facility", protected: true}},
		{rel: "internal/facility/internal/shared", want: location{area: areaContext, context: "facility", protected: true}},
		{rel: "internal/facility/internal/domain", want: location{area: areaContext, context: "facility", layer: layerDomain, protected: true}},
		{rel: "internal/facility/internal/domain/period", want: location{area: areaContext, context: "facility", layer: layerDomain, protected: true}},
		{rel: "internal/facility/internal/app", want: location{area: areaContext, context: "facility", layer: layerApp, protected: true}},
		{rel: "internal/facility/internal/adapter", want: location{area: areaContext, context: "facility", protected: true}},
		{
			rel:  "internal/facility/internal/adapter/postgres/postgrestest",
			want: location{area: areaContext, context: "facility", layer: layerAdapter, adapter: "postgres", protected: true},
		},
	}
	for _, tt := range tests {
		if got := locate(tt.rel); got != tt.want {
			t.Errorf("locate(%q) = %+v, want %+v", tt.rel, got, tt.want)
		}
	}
}

func TestCheckWithoutBackend(t *testing.T) {
	findings, err := Check(t.Context(), t.TempDir())
	if err != nil || len(findings) != 0 {
		t.Errorf("Check() = %v, %v; want no findings", findings, err)
	}
}

func TestCheckFileWithSyntaxErrors(t *testing.T) {
	dir := newRepo(t)
	// The parser still reads the imports of a file whose body is broken.
	writeFile(t, dir, bookingDomain+"/broken.go", "package domain\n\nimport \"os\"\n\nfunc broken( {\n")
	want := []string{bookingDomain + "/broken.go:3: [arch/domain-purity]"}
	if got := check(t, dir); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings = %q, want %q", got, want)
	}
}

// TestMessages pins the text of one finding of each rule: what an agent reads
// to fix the code.
func TestMessages(t *testing.T) {
	dir := newRepo(t)
	for name, content := range map[string]string{
		bookingApp + "/rooms.go":           goFileImporting("app", imp(catalogApp)),
		"backend/cmd/catalog/booking.go":   goFileImporting("main", imp("backend/internal/booking")),
		platformClock + "/booking.go":      goFileImporting("clock", imp(bookingDomain)),
		bookingHTTP + "/repo.go":           goFileImporting("http", imp(bookingPostgres)),
		bookingDomain + "/clock.go":        goFileImporting("domain", "os"),
		bookingDomain + "/now.go":          "package domain\n\nimport \"time\"\n\nvar now = time.Now()\n",
		bookingPostgres + "/queries/x.sql": "SELECT id FROM catalog.rooms;\n",
		catalogPostgres + "/queries/x.sql": "SELECT id FROM catalog.rooms;\n",
		bookingApp + "/tx.go":              bookingTx,
		bookingPostgres + "/drain.go":      opener("postgres", "_ = pgx.BeginFunc(ctx, db, nil)"),
		bookingApp + "/holds.go": holds("\treturn h.tx.Run(ctx, func(st Stores) error {\n" +
			"\t\t_ = h.mapping.Messages()\n\t\treturn h.tx.Run(ctx, save)\n\t})\n"),
		platformEvent + "/event.go": envelopeFile,
		bookingApp + "/notify.go":   reader("func size(e event.Envelope) int { return len(e.Data) }"),
		bookingApp + "/cancel.go": "package app\n\nimport \"context\"\n\n" +
			"func (b *Book) Cancel(ctx context.Context, room string) error { return nil }\n",
		platformAPIToken + "/apitoken.go": apitokenFile,
		bookingApp + "/caller.go":         goFileImporting("app", imp(platformAPIToken)),
		bookingAPI:                        apiDocument("web", "catalog"),
		bookingHTTP + "/traces.go":        goFileImporting("http", "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"),
	} {
		writeFile(t, dir, name, content)
	}
	// Book.Cancel alone has no line of who did what.
	wired("booking", "(*app.Holds).Hold")(t, dir)
	writeFile(t, dir, bookingGlossary, strings.Replace(readFile(t, dir, bookingGlossary), "| `Status` | status | Where a booking stands. |\n", "", 1))
	writeFile(t, dir, bookingJA, strings.Replace(readFile(t, dir, bookingJA), "| `Status` | 状態 | 予約の状態。 |\n", "", 1))
	findings, err := Check(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range findings {
		got[f.Rule] = f.String()
	}
	want := map[string]string{
		RuleContextImport: bookingApp + "/rooms.go:4: [arch/context-import] a package of the context booking imports " +
			catalogApp + ", which belongs to the context catalog. Fix: never import another context: call the HTTP API " +
			"of catalog through a client generated from contracts/http/catalog.openapi.yaml, in an adapter behind a port " +
			"of app, or subscribe to its events. See TPL-0005.",
		RuleModuleImport: "backend/cmd/catalog/booking.go:4: [arch/module-import] this file imports backend/internal/booking, " +
			"the package that wires the context booking together. Fix: only backend/cmd/booking may import it; other code " +
			"reaches booking through its HTTP API or its events. See TPL-0005.",
		RulePlatformImport: platformClock + "/booking.go:4: [arch/platform-import] this platform package imports " +
			bookingDomain + ", which belongs to the context booking. Fix: keep platform free of business code: move this " +
			"code into booking, or let the context hand platform what it needs as a parameter or an interface. See TPL-0004.",
		RuleLayer: bookingHTTP + "/repo.go:4: [arch/layer] the adapter http of the context booking imports " +
			bookingPostgres + ", the adapter postgres. Fix: adapters do not know each other: let each one depend on app " +
			"and domain only, and let module.go wire them together. See TPL-0004.",
		RuleDomainPurity: bookingDomain + "/clock.go:4: [arch/domain-purity] the domain imports os, which is not on the " +
			"allow-list of pure standard library packages. Fix: do the I/O in the use case in app, and pass the result to " +
			"the domain as a value: the current time as a time.Time, a new ID, data that the use case loaded first; " +
			"widening the allow-list in tools/internal/arch needs a decision record (skill write-adr). See TPL-0004.",
		RuleDomainClock: bookingDomain + "/now.go:5: [arch/domain-clock] the domain uses time.Now, which reads the clock. " +
			"Fix: take the current time as a time.Time argument, which the use case gets from its clock port; the package " +
			"time stays for its types, such as time.Time and time.Duration. See TPL-0004.",
		RuleGlossary: bookingGlossary + ":5: [arch/glossary] the exported type `Status` (booking.go:17) is not in the " +
			"glossary. Fix: add a row for `Status` to glossary.md and to its translation: the identifier, the term of the " +
			"business, and what it means. See TPL-0003.",
		RuleTransactionPort: bookingApp + "/holds.go:22: [arch/transaction-port] a function that Holds.Hold runs in a " +
			"transaction uses h.mapping, whose type Mapping is a port and not one of the stores of the transaction. Fix: " +
			"the function runs again after each conflict and holds its transaction open while it runs, so it touches the " +
			"database alone: call the port before Run, HandleFact, RunJob, or ReadStale, hand the answer to the function, and read again " +
			"inside the function, through its stores, what the decision rests on. See TPL-0032.",
		RuleTransactionNested: bookingApp + "/holds.go:23: [arch/transaction-nested] a function that Holds.Hold runs in " +
			"a transaction uses h.tx, whose type Transactions is the port of the transactions, and so starts a second " +
			"transaction. Fix: do the work of the transaction inside its function, through the stores that it receives; " +
			"a use case that needs two transactions runs them one after the other, not one inside the other. " +
			"See TPL-0032.",
		RuleTransactionBegin: bookingPostgres + "/drain.go:10: [arch/transaction-begin] this file opens a transaction " +
			"with pgx.BeginFunc, outside backend/internal/platform/postgres. Fix: hand the work to Run or ReadStale of " +
			"the port of the transactions of the context, which adapter/postgres implements with platform/postgres; a " +
			"form of transaction that platform/postgres lacks belongs there, as ActOnFact does, so that one package " +
			"begins and ends every transaction; if the call opens no transaction, give the method another name. " +
			"See TPL-0032.",
		RuleEventData: bookingApp + "/notify.go:" + readerLine + ": [arch/event-data] app reads e.Data, the data of an " +
			"integration event. Fix: read the data in adapter/event/, the one place of a context that knows the shape of an " +
			"event: the handler of a consumer translates it into an input of the use case in the words of the context, and " +
			"the mapping of a publisher writes it. See TPL-0031.",
		RuleActorInput: bookingApp + "/cancel.go:5: [arch/actor-input] the use case Book.Cancel takes string after its " +
			"context, which is no struct of the module; a use case is an exported function of app, or an exported method " +
			"of an exported type of app, whose first parameter is a context.Context. Fix: give the use case one input " +
			"after its context, a struct whose field Actor has the type Actor of the domain of the context (of app in a " +
			"context without a domain layer): the operation of adapter/http builds it from apitoken.CallerFrom, a " +
			"consumer of events or scheduled work as the process of the context; a function that is no use case takes " +
			"no context, or is not exported. See TPL-0030.",
		RuleActorContext: bookingApp + "/caller.go:4: [arch/actor-context] the app layer imports " + platformAPIToken +
			", which carries the caller of a request in a context; the domain and app read neither the actor nor any " +
			"other value from a context. Fix: take the actor as the field Actor of the input of the use case, which the " +
			"adapter that calls it builds: the operation of adapter/http from apitoken.CallerFrom, a consumer of events " +
			"or scheduled work as the process of the context; pass anything else that the use case needs in its input " +
			"as well. See TPL-0030.",
		RuleOneStep: catalogClient + ":1: [arch/one-step] booking calls the API of catalog through this client, and " +
			bookingAPI + " names catalog among the callers of booking, so a call from catalog waits for this call in " +
			"turn: two steps deep. Fix: a context that another context calls does not call a context itself; the web " +
			"server is no context in this rule. Keep in booking a copy of what it needs from catalog, which the events " +
			"of catalog feed, and remove this client; or let catalog keep a copy of what it needs from booking instead " +
			"of calling it, and take it out of x-callers. A design that needs the second step records a decision of the " +
			"project first (skill write-adr), which replaces this rule. See TPL-0033.",
		RuleTelemetryImport: bookingHTTP + "/traces.go:4: [arch/telemetry-import] this file imports " +
			"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp, which sets up, collects, or sends " +
			"telemetry; only backend/internal/platform/ may import it. Fix: add a span with the API of OpenTelemetry " +
			"alone (go.opentelemetry.io/otel, /trace, /attribute, /codes), and use platform/telemetry for the rest: " +
			"Start in cmd/, Client for a client of HTTP, telemetrytest in a test; a kit of a vendor belongs in the " +
			"configuration of the collector, never in the code. See TPL-0035.",
		RuleUseCaseLine: bookingApp + "/cancel.go:5: [arch/use-case-line] the use case Cancel has no line of who did " +
			"what: module.go of booking does not hand it to usecase.Change, usecase.ChangeWithoutResult, or usecase.Read. " +
			"Fix: in module.go, hand the adapter usecase.Change(logger, \"Cancel\", <the value of app>.Cancel, <what it " +
			"changed>) for a use case that changes something, usecase.ChangeWithoutResult for one that returns an error " +
			"alone, or usecase.Read(<the value of app>.Cancel) for one that only reads. See TPL-0035.",
	}
	for rule, text := range want {
		if got[rule] != text {
			t.Errorf("%s:\n got %s\nwant %s", rule, got[rule], text)
		}
	}
	var sql []string
	for _, f := range findings {
		if f.Rule == RuleSchemaReference {
			sql = append(sql, f.String())
		}
	}
	wantSQL := []string{
		bookingPostgres + "/queries/x.sql:1: [arch/schema-reference] catalog.rooms names the schema of the context " +
			"catalog. Fix: never read, write, or refer to the tables of another context: get the data of catalog through " +
			"its HTTP API or its events, and keep a copy in this context if it must be joined. See TPL-0005.",
		catalogPostgres + "/queries/x.sql:1: [arch/schema-reference] catalog.rooms names the schema of its own context. " +
			"Fix: write rooms without the schema: the search path of the roles of the context picks the schema " +
			"(db/bootstrap.sql), so the SQL stays the same if the context moves. See TPL-0009.",
	}
	if strings.Join(sql, "\n") != strings.Join(wantSQL, "\n") {
		t.Errorf("schema-reference:\n got %s\nwant %s", strings.Join(sql, "\n"), strings.Join(wantSQL, "\n"))
	}
}
