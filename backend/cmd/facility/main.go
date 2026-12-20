// Command facility serves the HTTP API of the Facility context.
//
// Configuration, from the environment:
//
//	DATABASE_URL       the PostgreSQL URL of the runtime role of Facility (required)
//	DATABASE_READ_URL  the same on the reader endpoint of the cluster, for the
//	                   reads that may be stale (optional; without it, they go to DATABASE_URL)
//	HTTP_ADDR          the address to listen on (default ":8080")
//	LOG_LEVEL          debug, info, warn, or error (default "info")
//
// The traces and the metrics go where the standard variables of
// OpenTelemetry say, such as OTEL_EXPORTER_OTLP_ENDPOINT; without them, the
// traces stay in the process and no metric is recorded (package telemetry).
//
// The tokens that the API accepts (TPL-0030, TPL-0033): those of the callers
// that x-callers of contracts/http/facility.openapi.yaml names, and of no
// other issuer, which either public key of the caller verifies. Each variable
// holds one public key of P-256 in PEM:
//
//	API_TOKEN_PUBLIC_KEY_1_<NAME>  for each caller, such as API_TOKEN_PUBLIC_KEY_1_WEB:
//	                               the public key of the caller (required)
//	API_TOKEN_PUBLIC_KEY_2_<NAME>  one more key of the caller, while a key is
//	                               replaced (optional; package apitoken says how)
//
// With the argument healthcheck, it asks the service that runs on this host
// for its health (GET /healthz on HTTP_ADDR) and exits with 0 when the service
// is healthy and 1 when it is not. The container image, which has no shell,
// runs it as its health check.
package main

import (
	"context"
	"io"
	"time"

	// The time zone database, so that the names of time zones resolve in a
	// container image that has none.
	_ "time/tzdata"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/config"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/httpserver"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
)

// service names the process in its log and in its traces.
const service = "facility"

func main() {
	httpserver.Main("facility", run)
}

func run(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	env := config.NewReader(getenv)
	databaseURL := env.Required("DATABASE_URL")
	databaseReadURL := env.Default("DATABASE_READ_URL", "")
	addr := env.Default(httpserver.AddrVariable, httpserver.DefaultAddr)
	logLevel := env.Default("LOG_LEVEL", "info")
	if err := env.Err(); err != nil {
		return err
	}
	logger, err := logging.New(stdout, logLevel, service)
	if err != nil {
		return err
	}
	stopTelemetry, err := telemetry.Start(ctx, getenv, service, logger)
	if err != nil {
		return err
	}
	defer stopTelemetry()
	db, err := postgres.OpenDB(ctx, databaseURL, databaseReadURL)
	if err != nil {
		return err
	}
	defer db.Close()

	handler, err := facility.NewHandler(facility.Deps{DB: db, Logger: logger, Now: time.Now, PublicKeys: apitoken.ReadPublicKeys(getenv)})
	if err != nil {
		return err
	}
	return httpserver.Run(ctx, addr, handler, logger)
}
