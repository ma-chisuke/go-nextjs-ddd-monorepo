package arch

import (
	"slices"
	"strconv"
	"testing"
)

func TestCheckImports(t *testing.T) {
	const (
		bookingRoot    = "backend/internal/booking"
		catalogRoot    = "backend/internal/catalog"
		bookingCatalog = "backend/internal/booking/internal/adapter/catalog"
	)
	runCases(t, []testCase{
		{name: "the fixture passes"},

		// arch/context-import
		{
			name:   "context-import fires on the app layer of another context",
			change: put(bookingApp+"/rooms.go", goFileImporting("app", imp(catalogApp))),
			want:   []string{bookingApp + "/rooms.go:4: [arch/context-import]"},
		},
		{
			name:   "context-import fires in a test file",
			change: put(catalogApp+"/booked_test.go", goFileImporting("app_test", imp(bookingDomain))),
			want:   []string{catalogApp + "/booked_test.go:4: [arch/context-import]"},
		},
		{
			name:   "context-import fires on the root package of another context, and module-import does not",
			change: put(bookingCatalog+"/wiring.go", goFileImporting("catalog", imp(catalogRoot))),
			want:   []string{bookingCatalog + "/wiring.go:4: [arch/context-import]"},
		},
		{
			name:   "context-import fires in the domain, and domain-purity does not",
			change: put(bookingDomain+"/room.go", goFileImporting("domain", imp(catalogApp))),
			want:   []string{bookingDomain + "/room.go:4: [arch/context-import]"},
		},
		{
			name:   "context-import fires in a file that build constraints exclude",
			change: put(catalogApp+"/legacy.go", "//go:build legacy\n\n"+goFileImporting("app", imp(bookingApp))),
			want:   []string{catalogApp + "/legacy.go:6: [arch/context-import]"},
		},
		{
			name: "context-import fires in a package whose every file build constraints exclude",
			change: put("backend/internal/catalog/internal/e2e/e2e_test.go",
				"//go:build e2e\n\n"+goFileImporting("e2e", imp(bookingRoot))),
			want: []string{"backend/internal/catalog/internal/e2e/e2e_test.go:6: [arch/context-import]"},
		},

		// arch/module-import
		{
			name:   "module-import fires on the command of another context",
			change: put("backend/cmd/catalog/booking.go", goFileImporting("main", imp(bookingRoot))),
			want:   []string{"backend/cmd/catalog/booking.go:4: [arch/module-import]"},
		},
		{
			name:   "module-import fires on a package outside cmd and internal",
			change: put("backend/report/report.go", goFileImporting("report", imp(catalogRoot))),
			want:   []string{"backend/report/report.go:4: [arch/module-import]"},
		},
		{
			name: "module-import fires on a package of a context outside its internal directory",
			change: all(
				put(catalogRoot+"/export/export.go", "package export\n"),
				put("backend/report/report.go", goFileImporting("report", imp(catalogRoot+"/export"))),
			),
			want: []string{"backend/report/report.go:4: [arch/module-import]"},
		},
		{
			name:   "module-import passes another command of the context",
			change: put("backend/cmd/booking/worker/worker.go", goFileImporting("worker", imp(bookingRoot))),
		},
		{
			name:   "module-import leaves an import of a package under internal/<context>/internal/ to the compiler",
			change: put("backend/cmd/catalog/app.go", goFileImporting("main", imp(catalogApp))),
		},

		// arch/platform-import
		{
			name:   "platform-import fires on a layer of a context",
			change: put(platformClock+"/booking.go", goFileImporting("clock", imp(bookingDomain))),
			want:   []string{platformClock + "/booking.go:4: [arch/platform-import]"},
		},
		{
			name:   "platform-import fires in a test file, on the root package of a context",
			change: put(platformClock+"/clock_test.go", goFileImporting("clock_test", imp(catalogRoot))),
			want:   []string{platformClock + "/clock_test.go:4: [arch/platform-import]"},
		},

		// arch/layer
		{
			name:   "layer fires when the domain imports app",
			change: put(bookingDomain+"/app.go", goFileImporting("domain", imp(bookingApp))),
			want:   []string{bookingDomain + "/app.go:4: [arch/layer]"},
		},
		{
			name:   "layer fires when the domain imports an adapter",
			change: put(bookingDomain+"/http.go", goFileImporting("domain", imp(bookingHTTP))),
			want:   []string{bookingDomain + "/http.go:4: [arch/layer]"},
		},
		{
			name:   "layer fires when app of a core context imports its adapter/postgres",
			change: put(bookingApp+"/repo.go", goFileImporting("app", imp(bookingPostgres))),
			want:   []string{bookingApp + "/repo.go:4: [arch/layer]"},
		},
		{
			name:   "layer fires when app of a transaction script imports an adapter other than postgres",
			change: put(catalogApp+"/http.go", goFileImporting("app", imp(catalogHTTP))),
			want:   []string{catalogApp + "/http.go:4: [arch/layer]"},
		},
		{
			name: "layer fires when app of a transaction script imports a package under adapter/postgres",
			change: all(
				put(catalogPostgres+"/postgrestest/fake.go", "package postgrestest\n"),
				put(catalogApp+"/fake.go", goFileImporting("app", imp(catalogPostgres+"/postgrestest"))),
			),
			want: []string{catalogApp + "/fake.go:4: [arch/layer]"},
		},
		{
			name:   "layer fires when an adapter imports another adapter",
			change: put(bookingHTTP+"/repo.go", goFileImporting("http", imp(bookingPostgres))),
			want:   []string{bookingHTTP + "/repo.go:4: [arch/layer]"},
		},
		{
			name:   "layer fires when a domain layer makes a transaction script a core context",
			change: put("backend/internal/catalog/internal/domain/room.go", "package domain\n\nfunc capacity() int { return 1 }\n"),
			// The glossary now describes the domain, which exports nothing yet.
			want: []string{
				catalogApp + "/rooms.go:6: [arch/layer]",
				catalogGlossary + ":10: [arch/glossary]",
				catalogGlossary + ":11: [arch/glossary]",
				catalogGlossary + ":12: [arch/glossary]",
				catalogGlossary + ":13: [arch/glossary]",
				catalogGlossary + ":9: [arch/glossary]",
			},
		},
		{
			name:   "layer passes a test that wires layers together",
			change: put(bookingDomain+"/wiring_test.go", goFileImporting("domain_test", imp(bookingApp), imp(bookingPostgres))),
		},

		// arch/domain-purity
		{
			name:   "domain-purity fires on os",
			change: put(bookingDomain+"/clock.go", goFileImporting("domain", "os")),
			want:   []string{bookingDomain + "/clock.go:4: [arch/domain-purity]"},
		},
		{
			name:   "domain-purity fires on context, and passes strings",
			change: put(bookingDomain+"/ctx.go", goFileImporting("domain", "context", "strings")),
			want:   []string{bookingDomain + "/ctx.go:4: [arch/domain-purity]"},
		},
		{
			name: "domain-purity fires on every impure package of the standard library",
			change: put(bookingDomain+"/impure.go", goFileImporting("domain", "database/sql", "net/http", "io",
				"log", "log/slog", "math/rand", "math/rand/v2", "crypto/rand", "sync")),
			want: []string{
				bookingDomain + "/impure.go:10: [arch/domain-purity]",
				bookingDomain + "/impure.go:11: [arch/domain-purity]",
				bookingDomain + "/impure.go:12: [arch/domain-purity]",
				bookingDomain + "/impure.go:4: [arch/domain-purity]",
				bookingDomain + "/impure.go:5: [arch/domain-purity]",
				bookingDomain + "/impure.go:6: [arch/domain-purity]",
				bookingDomain + "/impure.go:7: [arch/domain-purity]",
				bookingDomain + "/impure.go:8: [arch/domain-purity]",
				bookingDomain + "/impure.go:9: [arch/domain-purity]",
			},
		},
		{
			name:   "domain-purity fires on a third-party module",
			change: put(bookingDomain+"/id.go", goFileImporting("domain", "github.com/google/uuid")),
			want:   []string{bookingDomain + "/id.go:4: [arch/domain-purity]"},
		},
		{
			name:   "domain-purity fires on platform",
			change: put(bookingDomain+"/now.go", goFileImporting("domain", imp(platformClock))),
			want:   []string{bookingDomain + "/now.go:4: [arch/domain-purity]"},
		},
		{
			name: "domain-purity fires on a package of its own context outside the domain",
			change: all(
				put("backend/internal/booking/internal/shared/shared.go", "package shared\n"),
				put(bookingDomain+"/shared.go", goFileImporting("domain", imp("backend/internal/booking/internal/shared"))),
			),
			want: []string{bookingDomain + "/shared.go:4: [arch/domain-purity]"},
		},
		{
			name:   "domain-purity fires in a package under the domain",
			change: put(bookingDomain+"/period/io.go", goFileImporting("period", "io")),
			want:   []string{bookingDomain + "/period/io.go:4: [arch/domain-purity]"},
		},
		{
			name: "domain-purity passes the allow-list and the packages of the domain",
			change: put(bookingDomain+"/pure.go", goFileImporting("domain", "cmp", "errors", "fmt", "maps", "math",
				"net/mail", "regexp", "slices", "sort", "strconv", "strings", "time", "unicode", "unicode/utf8",
				imp(bookingDomain+"/period"))),
		},
		{
			name:   "domain-purity passes a test file",
			change: put(bookingDomain+"/io_test.go", goFileImporting("domain", "os", "testing")),
		},
		{
			name:   "domain-purity passes app",
			change: put(bookingApp+"/io.go", goFileImporting("app", "os", "database/sql")),
		},
	})
}

func TestCheckTelemetryImports(t *testing.T) {
	const (
		bookingCmd   = "backend/cmd/booking"
		catalogEvent = "backend/internal/catalog/internal/adapter/event"
	)
	runCases(t, []testCase{
		{
			name:   "telemetry-import fires on an exporter in an adapter",
			change: put(bookingHTTP+"/traces.go", goFileImporting("http", "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp")),
			want:   []string{bookingHTTP + "/traces.go:4: [arch/telemetry-import]"},
		},
		{
			name: "telemetry-import fires on the SDK, the instrumentation, a propagator, and the protocol",
			change: put(catalogApp+"/spans.go", goFileImporting("app",
				"go.opentelemetry.io/otel/sdk/trace",
				"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp",
				"go.opentelemetry.io/otel/propagation",
				"go.opentelemetry.io/otel/baggage",
				"go.opentelemetry.io/otel/semconv/v1.37.0",
				"go.opentelemetry.io/otel/metric",
				"go.opentelemetry.io/proto/otlp/trace/v1",
				"go.opentelemetry.io/auto/sdk",
			)),
			want: []string{
				catalogApp + "/spans.go:10: [arch/telemetry-import]",
				catalogApp + "/spans.go:11: [arch/telemetry-import]",
				catalogApp + "/spans.go:4: [arch/telemetry-import]",
				catalogApp + "/spans.go:5: [arch/telemetry-import]",
				catalogApp + "/spans.go:6: [arch/telemetry-import]",
				catalogApp + "/spans.go:7: [arch/telemetry-import]",
				catalogApp + "/spans.go:8: [arch/telemetry-import]",
				catalogApp + "/spans.go:9: [arch/telemetry-import]",
			},
		},
		{
			name: "telemetry-import fires on the kit of each vendor",
			change: put(catalogEvent+"/vendors.go", goFileImporting("event",
				"github.com/aws/aws-xray-sdk-go/xray",
				"github.com/aws/aws-sdk-go-v2/service/xray",
				"github.com/aws/aws-sdk-go-v2/service/cloudwatch",
				"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs",
				"github.com/aws/aws-embedded-metrics-golang/emf",
				"github.com/aws-observability/aws-otel-go/exporters/xrayudp",
				"gopkg.in/DataDog/dd-trace-go.v1/ddtrace/tracer",
				"github.com/DataDog/dd-trace-go/v2/ddtrace/tracer",
				"github.com/newrelic/go-agent/v3/newrelic",
				"go.elastic.co/apm/v2",
				"github.com/honeycombio/beeline-go",
				"github.com/getsentry/sentry-go",
				"github.com/instana/go-sensor",
				"github.com/lightstep/otel-launcher-go/launcher",
				"github.com/signalfx/splunk-otel-go/distro",
				"github.com/Dynatrace/OneAgent-SDK-for-Go/sdk",
				"github.com/prometheus/client_golang/prometheus",
				"github.com/opentracing/opentracing-go",
				"go.opencensus.io/trace",
				"github.com/uber/jaeger-client-go",
				"github.com/openzipkin/zipkin-go",
				"github.com/GoogleCloudPlatform/opentelemetry-operations-go/exporter/trace",
				"cloud.google.com/go/trace/apiv2",
			)),
			want: func() []string {
				var want []string
				for line := 4; line <= 26; line++ {
					want = append(want, catalogEvent+"/vendors.go:"+strconv.Itoa(line)+": [arch/telemetry-import]")
				}
				slices.Sort(want)
				return want
			}(),
		},
		{
			name:   "telemetry-import fires in a test file of a context",
			change: put(bookingHTTP+"/spans_test.go", goFileImporting("http_test", "go.opentelemetry.io/otel/sdk/trace/tracetest")),
			want:   []string{bookingHTTP + "/spans_test.go:4: [arch/telemetry-import]"},
		},
		{
			name:   "telemetry-import fires in a command",
			change: put(bookingCmd+"/traces.go", goFileImporting("main", "go.opentelemetry.io/otel/sdk/trace")),
			want:   []string{bookingCmd + "/traces.go:4: [arch/telemetry-import]"},
		},
		{
			name:   "telemetry-import fires outside cmd and internal",
			change: put("backend/test/smoke/traces_test.go", goFileImporting("smoke_test", "go.opentelemetry.io/otel/exporters/stdout/stdouttrace")),
			want:   []string{"backend/test/smoke/traces_test.go:4: [arch/telemetry-import]"},
		},
		{
			name:   "telemetry-import fires in the domain, and domain-purity does not",
			change: put(bookingDomain+"/spans.go", goFileImporting("domain", "go.opentelemetry.io/otel/sdk/trace")),
			want:   []string{bookingDomain + "/spans.go:4: [arch/telemetry-import]"},
		},
		{
			name: "telemetry-import passes the API of OpenTelemetry in a context",
			change: put(bookingApp+"/spans.go", goFileImporting("app",
				"go.opentelemetry.io/otel", "go.opentelemetry.io/otel/trace",
				"go.opentelemetry.io/otel/attribute", "go.opentelemetry.io/otel/codes")),
		},
		{
			name: "telemetry-import passes modules whose names only start like a kit",
			change: put(bookingApp+"/near.go", goFileImporting("app",
				"github.com/aws/aws-sdk-go-v2/service/xrayish", "github.com/DataDogFan/tool",
				"go.opentelemetry.iox/otel/sdk", "github.com/aws/aws-sdk-go-v2/service/sqs")),
		},
		{
			name: "telemetry-import passes platform",
			change: put(platformClock+"/traces.go", goFileImporting("clock",
				"go.opentelemetry.io/otel/sdk/trace", "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp",
				"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp", "github.com/aws/aws-xray-sdk-go/xray")),
		},
		{
			name:   "domain-purity still fires on the API of OpenTelemetry in the domain",
			change: put(bookingDomain+"/span.go", goFileImporting("domain", "go.opentelemetry.io/otel/trace")),
			want:   []string{bookingDomain + "/span.go:4: [arch/domain-purity]"},
		},
	})
}
