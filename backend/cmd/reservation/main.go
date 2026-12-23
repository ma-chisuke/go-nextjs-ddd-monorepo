// Command reservation runs the Reservation context: its HTTP API; with the
// argument relay, the relay that publishes its integration events; with the
// argument consumer, the consumer that handles the events of other contexts
// that Reservation receives, such as the retirement of a room in Facility,
// and runs the jobs of Reservation that its queue starts (jobs); or, with
// the argument job and the name of a job of the way task, such as
// `job summarize-usage`, one run of that job, which ends when its work is
// done. The four are separate processes of one image (TPL-0014, TPL-0036).
//
// Configuration of the API, from the environment:
//
//	DATABASE_URL       the PostgreSQL URL of the runtime role of Reservation (required)
//	DATABASE_READ_URL  the same on the reader endpoint of the cluster, for the
//	                   reads that may be stale (optional; without it, they go to DATABASE_URL)
//	FACILITY_API_URL   the base URL of the Facility API, such as http://facility:8080 (required)
//	HTTP_ADDR          the address to listen on (default ":8080")
//	LOG_LEVEL          debug, info, warn, or error (default "info")
//
// The tokens of the API (TPL-0030, TPL-0033). The API accepts the tokens of
// the callers that x-callers of contracts/http/reservation.openapi.yaml names,
// and of no other issuer, which either public key of the caller verifies.
// Each variable holds one key of P-256 in PEM:
//
//	API_TOKEN_PUBLIC_KEY_1_<NAME>  for each caller, such as API_TOKEN_PUBLIC_KEY_1_WEB:
//	                               the public key of the caller (required)
//	API_TOKEN_PUBLIC_KEY_2_<NAME>  one more key of the caller, while a key is
//	                               replaced (optional; package apitoken says how)
//	API_TOKEN_SIGNING_KEY          the private key with which Reservation signs the
//	                               tokens of its calls to Facility, as the issuer
//	                               reservation, in PKCS #8 (required)
//
// Configuration of the relay, which uses the writer alone:
//
//	DATABASE_URL    the PostgreSQL URL of the runtime role of Reservation (required)
//	EVENT_BUS_NAME  the name of the EventBridge event bus to publish to (required)
//	AWS_REGION      the AWS region (required; ECS sets it)
//	HTTP_ADDR       the address of the health check (default ":8080")
//	LOG_LEVEL       debug, info, warn, or error (default "info")
//
// Configuration of the consumer, which uses the writer alone:
//
//	DATABASE_URL      the PostgreSQL URL of the runtime role of Reservation (required)
//	EVENTS_QUEUE_URL  the URL of the SQS queue that holds the events for Reservation (required)
//	AWS_REGION        the AWS region (required; ECS sets it)
//	HTTP_ADDR         the address of the health check (default ":8080")
//	LOG_LEVEL         debug, info, warn, or error (default "info")
//
// The local environment also points the relay and the consumer at AWS
// Emulator, with the variables that package awsconfig describes.
//
// Configuration of a run of a job, which uses the writer alone and calls no
// API, since a task of a job cannot reach one (TPL-0036):
//
//	DATABASE_URL  the PostgreSQL URL of the runtime role of Reservation (required)
//	LOG_LEVEL     debug, info, warn, or error (default "info")
//
// A run holds the lock of its job for the whole run, and exits with 0 when
// the job did its work or another run held the lock, and with 1 when it
// failed or the command lists no job of that name and way (job.RunTask).
//
// The traces and the metrics of the API, of the relay, of the consumer, and
// of a run of a job go where the standard variables of OpenTelemetry say,
// such as OTEL_EXPORTER_OTLP_ENDPOINT; without them, the traces stay in the
// process and no metric is recorded (package telemetry).
//
// With the argument healthcheck, it asks the process that runs on this host
// for its health (GET /healthz on HTTP_ADDR) and exits with 0 when the process
// is healthy and 1 when it is not. The container image, which has no shell,
// runs it as its health check, for the API, the relay, and the consumer
// alike; a run of a job serves none, and ends by itself.
package main

import (
	"context"
	"io"
	"time"

	// The time zone database, so that the time zones of rooms resolve in a
	// container image that has none.
	_ "time/tzdata"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/awsconfig"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/awsevents"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/config"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/httpserver"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation"
)

// The names of the processes in their logs and in their traces.
const (
	apiService      = "reservation"
	relayService    = "reservation-relay"
	consumerService = "reservation-consumer"
	jobService      = "reservation-job"
)

// jobs are the jobs of Reservation, each with its handler (TPL-0036). The
// file infra/live/_units/contexts/reservation.jobs.json gives each its
// schedule and its way, and lint-arch (rule arch/job-list) fails when the two
// lists do not name the same jobs. The consumer runs the jobs of the way
// job.Queue, whose schedules put an invocation on the queue of Reservation;
// the mode job runs a job of the way job.Task, whose schedule starts a task
// of its own.
var jobs = job.List[reservation.ConsumerDeps]{
	{Name: "remind-organizers", Way: job.Queue, New: reservation.NewReminder},
	{Name: "summarize-usage", Way: job.Task, New: reservation.NewUsageSummary},
}

func main() {
	httpserver.Main("reservation", run,
		httpserver.Mode{Name: "relay", Run: runRelay}, httpserver.Mode{Name: "consumer", Run: runConsumer},
		httpserver.Mode{Name: "job", Arg: "<job>", RunArg: runJob})
}

func run(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	env := config.NewReader(getenv)
	databaseURL := env.Required("DATABASE_URL")
	databaseReadURL := env.Default("DATABASE_READ_URL", "")
	facilityAPIURL := env.Required("FACILITY_API_URL")
	addr := env.Default(httpserver.AddrVariable, httpserver.DefaultAddr)
	logLevel := env.Default("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	signer, err := apitoken.ReadSigner(getenv, "reservation")
	if err != nil {
		return err
	}
	logger, err := logging.New(stdout, logLevel, apiService)
	if err != nil {
		return err
	}
	stopTelemetry, err := telemetry.Start(ctx, getenv, apiService, logger)
	if err != nil {
		return err
	}
	defer stopTelemetry()
	db, err := postgres.OpenDB(ctx, databaseURL, databaseReadURL)
	if err != nil {
		return err
	}
	defer db.Close()

	handler, err := reservation.NewHandler(reservation.Deps{
		DB:             db,
		Logger:         logger,
		Now:            time.Now,
		FacilityAPIURL: facilityAPIURL,
		PublicKeys:     apitoken.ReadPublicKeys(getenv),
		Signer:         signer,
	})
	if err != nil {
		return err
	}
	return httpserver.Run(ctx, addr, handler, logger)
}

// runRelay publishes the events that the API wrote to the outbox of
// Reservation to the event bus, until ctx is canceled.
func runRelay(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	env := config.NewReader(getenv)
	databaseURL := env.Required("DATABASE_URL")
	bus := env.Required("EVENT_BUS_NAME")
	addr := env.Default(httpserver.AddrVariable, httpserver.DefaultAddr)
	logLevel := env.Default("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	logger, err := logging.New(stdout, logLevel, relayService)
	if err != nil {
		return err
	}
	stopTelemetry, err := telemetry.Start(ctx, getenv, relayService, logger)
	if err != nil {
		return err
	}
	defer stopTelemetry()
	cfg, err := awsconfig.Load(ctx, getenv)
	if err != nil {
		return err
	}
	// Before the relay marks anything as published: a bus that does not
	// exist must stop the relay, not swallow the events.
	publisher := awsevents.NewPublisher(cfg, bus)
	if err := publisher.Ready(ctx); err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	relay := reservation.NewRelay(reservation.RelayDeps{Pool: pool, Logger: logger, Now: time.Now}, publisher)
	return httpserver.RunWorker(ctx, addr, logger, relay.Run)
}

// runConsumer hands the events of the queue of Reservation to the handler of
// the context, and the invocations of its jobs to the handler of each job,
// and deletes the facts of old invocations from the inbox once an hour,
// until ctx is canceled. An event or an invocation that fails comes again,
// and after the last attempt waits in the dead-letter queue of Reservation,
// as does the invocation of a job that is not in jobs.
func runConsumer(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	env := config.NewReader(getenv)
	databaseURL := env.Required("DATABASE_URL")
	queueURL := env.Required("EVENTS_QUEUE_URL")
	addr := env.Default(httpserver.AddrVariable, httpserver.DefaultAddr)
	logLevel := env.Default("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	logger, err := logging.New(stdout, logLevel, consumerService)
	if err != nil {
		return err
	}
	stopTelemetry, err := telemetry.Start(ctx, getenv, consumerService, logger)
	if err != nil {
		return err
	}
	defer stopTelemetry()
	cfg, err := awsconfig.Load(ctx, getenv)
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	deps := reservation.ConsumerDeps{DB: postgres.NewDB(pool), Logger: logger, Now: time.Now}
	handle, err := reservation.NewEventHandler(deps)
	if err != nil {
		return err
	}
	handlers, err := jobs.Handlers(job.Queue, deps)
	if err != nil {
		return err
	}
	consumer := awsevents.NewConsumer(cfg, queueURL, logger, awsevents.ConsumerConfig{})
	// The inbox keeps the fact of each invocation of a job for as long as a
	// delivery of it can come, and the timer deletes it after that.
	pruner := reservation.NewInvocationPruner(deps)
	return httpserver.RunWorker(ctx, addr, logger, func(ctx context.Context) error {
		return consumer.Run(ctx, job.Dispatch("reservation", handlers, handle, logger))
	}, pruner.Run)
}

// runJob runs the job name of the way task once, under its lock, and ends:
// the task definition of the job runs it as `job <name>`, and so does
// `make job` in the local system (TPL-0036).
func runJob(ctx context.Context, name string, getenv func(string) string, stdout io.Writer) error {
	env := config.NewReader(getenv)
	databaseURL := env.Required("DATABASE_URL")
	logLevel := env.Default("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	logger, err := logging.New(stdout, logLevel, jobService)
	if err != nil {
		return err
	}
	stopTelemetry, err := telemetry.Start(ctx, getenv, jobService, logger)
	if err != nil {
		return err
	}
	defer stopTelemetry()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	db := postgres.NewDB(pool)
	handlers, err := jobs.Handlers(job.Task, reservation.ConsumerDeps{DB: db, Logger: logger, Now: time.Now})
	if err != nil {
		return err
	}
	return job.RunTask(ctx, "reservation", name, handlers, postgres.JobLock(db), logger)
}
