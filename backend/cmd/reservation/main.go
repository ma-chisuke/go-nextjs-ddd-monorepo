// Command reservation runs the Reservation context: its HTTP API, or, with
// the argument relay, the relay that publishes its integration events. The
// two are separate processes of one image (TPL-0014).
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
// The local environment also points the relay at AWS Emulator, with the
// variables that package awsconfig describes.
//
// The traces and the metrics of the API and of the relay go where the
// standard variables of OpenTelemetry say, such as
// OTEL_EXPORTER_OTLP_ENDPOINT; without them, the traces stay in the process
// and no metric is recorded (package telemetry).
//
// With the argument healthcheck, it asks the process that runs on this host
// for its health (GET /healthz on HTTP_ADDR) and exits with 0 when the process
// is healthy and 1 when it is not. The container image, which has no shell,
// runs it as its health check, for the API and for the relay alike.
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
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation"
)

// The names of the two processes in their logs and in their traces.
const (
	apiService   = "reservation"
	relayService = "reservation-relay"
)

func main() {
	httpserver.Main("reservation", run, httpserver.Mode{Name: "relay", Run: runRelay})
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
