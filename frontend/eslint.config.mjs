// ESLint for the frontend: the rules of Next.js (eslint-config-next), the
// type-aware rules of typescript-eslint, and the boundaries of the layout
// (eslint-plugin-boundaries). Prettier owns formatting. `make check` runs it,
// because Next.js 16 removed `next lint` and `next build` no longer lints.
// https://nextjs.org/docs/app/api-reference/config/eslint
import nextVitals from "eslint-config-next/core-web-vitals";
import nextTypescript from "eslint-config-next/typescript";
import boundaries from "eslint-plugin-boundaries";
import { defineConfig, globalIgnores } from "eslint/config";
import tseslint from "typescript-eslint";

// A module that must never reach the browser lives in a `server/` directory
// and imports "server-only", so that Next.js fails the build if a client
// component imports it.
const serverModules = ["src/**/server/**/*.{ts,tsx}"];

const clientImportsServer = {
  selector:
    'Program:has(> ExpressionStatement[directive="use client"]) ImportDeclaration[source.value=/(^|\\/)server(\\/|$)/]',
  message:
    "A client component must not import a server module. Pass the data from a server component instead.",
};

// The telemetry of the web server lives in src/lib/telemetry/, which
// src/instrumentation.ts starts: only they import a package of OpenTelemetry,
// or a kit of a vendor of monitoring (TPL-0035). The kits are those that
// tools/internal/arch/telemetry.go keeps out of the contexts of the backend,
// as the registry of npm names them.
const telemetryModules = ["src/lib/telemetry/**", "src/instrumentation.ts"];
const telemetryKits = [
  // OpenTelemetry: the API, the SDK, the exporters, the instrumentation, and
  // the kits that build on it.
  "@opentelemetry/.+",
  "@vercel/otel",
  // AWS: X-Ray, CloudWatch, Application Signals, the embedded metric format,
  // and the distribution of OpenTelemetry.
  "aws-xray-sdk(-.+)?",
  "@aws-sdk/client-(xray|cloudwatch|cloudwatch-logs|application-signals)",
  "aws-embedded-metrics",
  "@aws/aws-distro-opentelemetry-.+",
  // Google Cloud, Azure, Datadog, New Relic, Elastic, Honeycomb, Sentry,
  // Instana, Lightstep, Splunk, Dynatrace, and Grafana.
  "@google-cloud/trace-agent",
  "@google-cloud/opentelemetry-.+",
  "@azure/monitor-opentelemetry(-.+)?",
  "applicationinsights",
  "dd-trace",
  "@datadog/.+",
  "newrelic",
  "@newrelic/.+",
  "elastic-apm-node",
  "@elastic/opentelemetry-node",
  "@honeycombio/.+",
  "@sentry/.+",
  "@instana/.+",
  "lightstep-tracer",
  "@lightstep/.+",
  "@splunk/.+",
  "@dynatrace/.+",
  "@grafana/faro-.+",
  "@pyroscope/nodejs",
  // Prometheus, and the predecessors of OpenTelemetry.
  "prom-client",
  "opentracing",
  "@opencensus/.+",
  "jaeger-client",
  "zipkin(-.+)?",
];
const telemetryKit = `^(${telemetryKits.join("|")})(/.*)?$`;
const telemetryMessage =
  "Only src/lib/telemetry/ and src/instrumentation.ts import a package of telemetry (TPL-0035). Use what src/lib/telemetry/ exports.";
const dynamicTelemetryImport = {
  selector: `:matches(ImportExpression, CallExpression[callee.name="require"]) > Literal[value=/${telemetryKit.replaceAll("/", "\\/")}/]`,
  message: telemetryMessage,
};

export default defineConfig([
  globalIgnores([".next/**", "out/**", "build/**", "next-env.d.ts", "**/*.gen.ts"]),
  ...nextVitals,
  ...nextTypescript,
  {
    rules: {
      // The rule is for the Pages Router; this frontend uses the App Router only.
      "@next/next/no-html-link-for-pages": "off",
    },
  },
  {
    files: ["**/*.{ts,tsx,mts,cts}"],
    extends: [tseslint.configs.strictTypeChecked],
    languageOptions: {
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
  },
  {
    // The layout: routes use features and lib, a feature (one bounded context)
    // uses lib but never another feature, and lib never uses a feature.
    // src/lib/api holds the types generated from the OpenAPI contracts.
    files: ["src/**/*.{ts,tsx}"],
    plugins: { boundaries },
    settings: {
      "boundaries/elements": [
        { type: "app", pattern: "src/app", partialMatch: false },
        { type: "feature", pattern: "src/features/*", partialMatch: false, capture: ["context"] },
        { type: "api", pattern: "src/lib/api", partialMatch: false },
        { type: "lib", pattern: "src/lib", partialMatch: false },
      ],
    },
    rules: {
      // Imports inside one element (one route tree, one feature) are always allowed.
      "boundaries/dependencies": [
        "error",
        {
          default: "disallow",
          policies: [
            {
              from: { element: { type: "app" } },
              allow: { to: { element: { types: { anyOf: ["feature", "lib", "api"] } } } },
            },
            {
              from: { element: { type: "feature" } },
              allow: { to: { element: { types: { anyOf: ["lib", "api"] } } } },
            },
            {
              from: { element: { type: "lib" } },
              allow: { to: { element: { type: "api" } } },
            },
            {
              from: { element: { type: "api" } },
              allow: { to: { element: { type: "lib" } } },
            },
          ],
        },
      ],
      "no-restricted-syntax": ["error", clientImportsServer, dynamicTelemetryImport],
      // The log of the web server is one JSON object a line on standard
      // output, which src/lib/telemetry/log.ts alone writes (TPL-0035).
      "no-console": "error",
    },
  },
  {
    files: ["src/**/*.{ts,tsx}"],
    ignores: ["src/lib/telemetry/log.ts", "src/lib/telemetry/log.test.ts"],
    rules: {
      "no-restricted-properties": [
        "error",
        ...["stdout", "stderr"].map((property) => ({
          object: "process",
          property,
          message: "Only src/lib/telemetry/log.ts writes to standard output (TPL-0035).",
        })),
      ],
    },
  },
  {
    files: ["**/*.{js,mjs,cjs,ts,tsx,mts,cts}"],
    ignores: telemetryModules,
    rules: {
      "no-restricted-imports": [
        "error",
        { patterns: [{ regex: telemetryKit, message: telemetryMessage }] },
      ],
    },
  },
  {
    files: telemetryModules,
    rules: {
      "no-restricted-syntax": ["error", clientImportsServer],
    },
  },

  {
    // The test runner of Node returns a promise from `test`, and runs the
    // test by itself: nothing waits for that promise.
    files: ["src/**/*.test.ts"],
    rules: {
      "@typescript-eslint/no-floating-promises": [
        "error",
        {
          allowForKnownSafeCalls: [
            { from: "package", name: ["test", "describe", "it"], package: "node:test" },
          ],
        },
      ],
    },
  },
  {
    files: serverModules,
    rules: {
      "no-restricted-syntax": [
        "error",
        {
          selector: 'Program:not(:has(> ImportDeclaration[source.value="server-only"]))',
          message: 'A module in a server/ directory must import "server-only".',
        },
        dynamicTelemetryImport,
      ],
    },
  },
]);
