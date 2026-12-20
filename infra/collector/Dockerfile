# The collector of OpenTelemetry that runs beside every process in AWS
# (TPL-0035): the second container of each task of the modules context-service
# and web. The process sends its spans and its metrics to the collector on the
# loopback address of the task, and the collector sends them on, signed with
# the role of the task, to AWS X-Ray and Amazon CloudWatch. config.yaml next
# to this file is the one place that names where they go
# (docs/guides/observe.md says how to send them elsewhere).
#
#   docker build --platform linux/amd64 --tag collector infra/collector
#
# tools/scripts/images.sh builds and pushes the image with the other images of
# an environment, and checks that the collector accepts its configuration
# (`otelcol-contrib validate`) before it pushes. `make test-collector-image`
# also sends one span and one metric through it to a stand-in of the
# endpoints (tools/scripts/collector-image.sh). The local system runs no
# collector: without an address, its processes send nothing.
#
# The base is the contrib distribution of the OpenTelemetry project, which
# holds the extension that signs requests with Signature Version 4
# (sigv4auth); the core distribution does not. It is a static binary on an
# empty image, and runs as a user other than root.
#
# Renovate updates the tag and the digest. A minor release of the collector
# can rename a component or a setting: `make test-collector-image` shows
# whether config.yaml still holds.

FROM ghcr.io/open-telemetry/opentelemetry-collector-releases/opentelemetry-collector-contrib:0.167.0@sha256:f563e1c93442c64c14b6922c9ec92ef611b74af509987e17014e685d64f2b8d0

LABEL org.opencontainers.image.title="collector" \
      org.opencontainers.image.description="The collector of OpenTelemetry in every task of an environment" \
      org.opencontainers.image.source="https://github.com/ma-chisuke/go-nextjs-ddd-monorepo"

COPY config.yaml /etc/otelcol-contrib/config.yaml

# The user of the base image, by number.
USER 10001:10001

ENTRYPOINT ["/otelcol-contrib"]
CMD ["--config", "/etc/otelcol-contrib/config.yaml"]
