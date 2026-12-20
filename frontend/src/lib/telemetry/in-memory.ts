// Telemetry in memory, for the unit tests of this directory: the SDK as
// start.ts installs it, spans without queries included (queryless.ts), with
// an exporter of spans and a reader of metrics
// that keep what they get, so that a test reads the spans that ended and the
// metrics that were recorded. Only the tests import it.

import { context, metrics, propagation, trace, type Meter } from "@opentelemetry/api";
import { AsyncLocalStorageContextManager } from "@opentelemetry/context-async-hooks";
import { W3CTraceContextPropagator } from "@opentelemetry/core";
import { MeterProvider, MetricReader, type ScopeMetrics } from "@opentelemetry/sdk-metrics";
import {
  InMemorySpanExporter,
  SimpleSpanProcessor,
  TracerProvider,
  type SpanProcessor,
} from "@opentelemetry/sdk-trace";

import { spanProcessors } from "./queryless.ts";

// A reader that collects when a test asks.
class TestReader extends MetricReader {
  protected onForceFlush(): Promise<void> {
    return Promise.resolve();
  }

  protected onShutdown(): Promise<void> {
    return Promise.resolve();
  }
}

/** What a test reads of the telemetry in memory. */
export interface InMemory {
  /** The spans that ended, in the order in which they ended. */
  spans: InMemorySpanExporter;
  /** The metrics recorded so far, by the scope that recorded them. */
  collect(): Promise<ScopeMetrics[]>;
}

/**
 * Installs the SDK for the process with telemetry in memory, and the span
 * processors that `processors` makes with the meter of the provider.
 */
export function installInMemory(
  processors: (meter: Meter) => SpanProcessor[] = () => [],
): InMemory {
  const spans = new InMemorySpanExporter();
  const reader = new TestReader();
  const meters = new MeterProvider({ readers: [reader] });
  context.setGlobalContextManager(new AsyncLocalStorageContextManager().enable());
  propagation.setGlobalPropagator(new W3CTraceContextPropagator());
  metrics.setGlobalMeterProvider(meters);
  trace.setGlobalTracerProvider(
    new TracerProvider({
      spanProcessors: spanProcessors([
        new SimpleSpanProcessor({ exporter: spans }),
        ...processors(meters.getMeter("test")),
      ]),
    }),
  );
  return {
    spans,
    async collect() {
      const { resourceMetrics } = await reader.collect();
      return resourceMetrics.scopeMetrics;
    },
  };
}
