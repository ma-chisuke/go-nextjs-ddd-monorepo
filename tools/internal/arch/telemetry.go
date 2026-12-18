package arch

import (
	"strings"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// telemetryAPI is what code outside platform may import of OpenTelemetry:
// the API with which it adds a span, an attribute, or a status, which does
// nothing until platform/telemetry sets up the SDK (TPL-0035).
var telemetryAPI = map[string]bool{
	"go.opentelemetry.io/otel":           true,
	"go.opentelemetry.io/otel/attribute": true,
	"go.opentelemetry.io/otel/codes":     true,
	"go.opentelemetry.io/otel/trace":     true,
}

// telemetryKits are the modules that set up, collect, or send telemetry, each
// with the packages under it: OpenTelemetry apart from its API, with its SDK,
// exporters, propagators, instrumentation libraries, and the kits that build
// on it, and the kits of the vendors of monitoring. Only platform imports
// them, so that the code of a context names no vendor (TPL-0035).
var telemetryKits = []string{
	// OpenTelemetry: the SDK, the exporters, the propagators, the bridges,
	// contrib with its instrumentation, the automatic instrumentation, the
	// collector, and the protocol.
	"go.opentelemetry.io",
	"github.com/open-telemetry",
	// AWS: X-Ray, CloudWatch, Application Signals, the embedded metric
	// format, and the distribution of OpenTelemetry.
	"github.com/aws/aws-xray-sdk-go",
	"github.com/aws/aws-sdk-go-v2/service/xray",
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch",
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs",
	"github.com/aws/aws-sdk-go-v2/service/applicationsignals",
	"github.com/aws/aws-embedded-metrics-golang",
	"github.com/aws-observability",
	// Google Cloud: Cloud Trace and its exporters.
	"cloud.google.com/go/trace",
	"github.com/GoogleCloudPlatform/opentelemetry-operations-go",
	// Datadog.
	"gopkg.in/DataDog/dd-trace-go.v1",
	"github.com/DataDog",
	// New Relic.
	"github.com/newrelic",
	// Elastic APM.
	"go.elastic.co/apm",
	"github.com/elastic/apm-agent-go",
	// Honeycomb.
	"github.com/honeycombio",
	// Sentry.
	"github.com/getsentry",
	// Instana.
	"github.com/instana",
	// Lightstep.
	"github.com/lightstep",
	// Splunk and SignalFx.
	"github.com/signalfx",
	// Dynatrace.
	"github.com/Dynatrace",
	// Grafana: the SDK of the distribution of OpenTelemetry, and Pyroscope.
	"github.com/grafana/otel-profiling-go",
	"github.com/grafana/pyroscope-go",
	// Prometheus: its client, which exposes metrics.
	"github.com/prometheus/client_golang",
	// The predecessors of OpenTelemetry: OpenTracing, OpenCensus, Jaeger,
	// and Zipkin.
	"github.com/opentracing",
	"go.opencensus.io",
	"contrib.go.opencensus.io",
	"github.com/uber/jaeger-client-go",
	"github.com/uber/jaeger-lib",
	"github.com/openzipkin",
}

// telemetryKit reports whether an import path belongs to a kit of telemetry.
func telemetryKit(target string) bool {
	if telemetryAPI[target] {
		return false
	}
	for _, kit := range telemetryKits {
		if target == kit || strings.HasPrefix(target, kit+"/") {
			return true
		}
	}
	return false
}

// judgeTelemetry applies the rule telemetry-import to an import of a package
// outside platform, test files included, and reports whether it fired.
func (c *checker) judgeTelemetry(e importEdge) bool {
	if e.inside || e.pkg.loc.area == areaPlatform || !telemetryKit(e.target) {
		return false
	}
	c.add(finding.Finding{
		Path: e.file.path, Line: e.line, Rule: RuleTelemetryImport, See: seeTelemetry,
		Message: "this file imports " + e.target + ", which sets up, collects, or sends telemetry; " +
			"only backend/internal/platform/ may import it",
		Fix: "add a span with the API of OpenTelemetry alone (go.opentelemetry.io/otel, /trace, /attribute, /codes), " +
			"and use platform/telemetry for the rest: Start in cmd/, Client for a client of HTTP, telemetrytest " +
			"in a test; a kit of a vendor belongs in the configuration of the collector, never in the code",
	})
	return true
}
