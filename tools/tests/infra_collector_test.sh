#!/usr/bin/env bash
# Tests for tools/scripts/infra-collector.sh: the task definitions that the
# services run, each with the collector of OpenTelemetry beside its process.
# The containers are those of the rehearsal of the sample contexts; nothing
# here runs Terraform or reaches the emulator.
#
# Usage: tools/tests/infra_collector_test.sh   (`make test-infra-collector` runs it)
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/infra-collector-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# The units of stg that register task definitions.
mkdir -p "$tmp/infra/live/stg/web" "$tmp/infra/live/stg/contexts/facility" \
  "$tmp/infra/live/stg/contexts/notification" "$tmp/infra/live/stg/contexts/reservation"
touch "$tmp/infra/live/stg/env.hcl" "$tmp/infra/live/stg/web/terragrunt.hcl" \
  "$tmp/infra/live/stg/contexts/facility/terragrunt.hcl" \
  "$tmp/infra/live/stg/contexts/notification/terragrunt.hcl" \
  "$tmp/infra/live/stg/contexts/reservation/terragrunt.hcl"

tab=$(printf '\t')
registry=000000000000.dkr.ecr.ap-northeast-1.amazonaws.com
collector="$registry/collector:0123456789abcdef"
# The containers of the samples: the process and the collector of each task.
containers=$(
  cat << EOF
stg-facility stg/contexts/facility facility $registry/facility:1 true http://127.0.0.1:4318 START
stg-facility stg/contexts/facility collector $collector true - -
stg-notification-worker stg/contexts/notification notification $registry/notification:1 true http://127.0.0.1:4318 START
stg-notification-worker stg/contexts/notification collector $collector true - -
stg-reservation stg/contexts/reservation reservation $registry/reservation:1 true http://127.0.0.1:4318 START
stg-reservation stg/contexts/reservation collector $collector true - -
stg-reservation-relay stg/contexts/reservation reservation $registry/reservation:1 true http://127.0.0.1:4318 START
stg-reservation-relay stg/contexts/reservation collector $collector true - -
stg-web stg/web web $registry/web:1 true http://127.0.0.1:4318 START
stg-web stg/web collector $collector true - -
EOF
)

cases=0
failures=0
# expect <case> <containers> <expected output> <expected status>
expect() {
  local name="$1" got status
  cases=$((cases + 1))
  tr ' ' "$tab" <<< "$2" > "$tmp/containers"
  got=$(cd "$tmp" && "$root/tools/scripts/infra-collector.sh" infra/live/stg containers 2>&1)
  status=$?
  if [ "$got" != "$3" ] || [ "$status" -ne "$4" ]; then
    printf 'FAIL %s (status %s, want %s)\n--- got\n%s\n--- want\n%s\n' "$name" "$status" "$4" "$got" "$3"
    failures=$((failures + 1))
  fi
}

# The task definitions of the samples hold.
expect samples "$containers" "" 0

# A task definition without a collector, and one whose unit has no tag.
expect no-collector "$(grep -v '^stg-web stg/web collector' <<< "$containers")
stg-other - other $registry/other:1 true http://127.0.0.1:4318 START" "$(
  cat << 'EOF'
infra/live/stg/web/terragrunt.hcl:1: [rehearse/collector] the task definition stg-web runs no collector: every task runs the collector of OpenTelemetry as a second container (TPL-0035)
infra/live/stg/env.hcl:1: [rehearse/collector] the task definition stg-other runs no collector: every task runs the collector of OpenTelemetry as a second container (TPL-0035)
EOF
)" 1

# A process that sends elsewhere, one that sends nowhere, and one that starts
# without waiting for the collector.
expect process "$(grep -v '^stg-reservation' <<< "$containers")
stg-reservation stg/contexts/reservation reservation $registry/reservation:1 true http://localhost:4318 START
stg-reservation stg/contexts/reservation collector $collector true - -
stg-reservation-relay stg/contexts/reservation reservation $registry/reservation:1 true - -
stg-reservation-relay stg/contexts/reservation collector $collector true - -" "$(
  cat << 'EOF'
infra/live/stg/contexts/reservation/terragrunt.hcl:1: [rehearse/collector] the container reservation of the task definition stg-reservation does not send to the collector: OTEL_EXPORTER_OTLP_ENDPOINT is http://localhost:4318, not http://127.0.0.1:4318 (TPL-0035)
infra/live/stg/contexts/reservation/terragrunt.hcl:1: [rehearse/collector] the container reservation of the task definition stg-reservation-relay does not send to the collector: OTEL_EXPORTER_OTLP_ENDPOINT is not set, not http://127.0.0.1:4318 (TPL-0035)
infra/live/stg/contexts/reservation/terragrunt.hcl:1: [rehearse/collector] the container reservation of the task definition stg-reservation-relay does not wait for the collector to start, and could stop after it: it needs dependsOn on the container collector (TPL-0035)
EOF
)" 1

# A collector that is not essential, and one of another image.
expect collector "$(grep -v '^stg-facility' <<< "$containers")
stg-facility stg/contexts/facility facility $registry/facility:1 true http://127.0.0.1:4318 HEALTHY
stg-facility stg/contexts/facility collector public.ecr.aws/aws-observability/aws-otel-collector:v0.51.0 false - -" "$(
  cat << 'EOF'
infra/live/stg/contexts/facility/terragrunt.hcl:1: [rehearse/collector] the collector of the task definition stg-facility is not essential: a task whose collector stopped would run on, and lose its telemetry unseen (TPL-0035)
infra/live/stg/contexts/facility/terragrunt.hcl:1: [rehearse/collector] the collector of the task definition stg-facility runs the image public.ecr.aws/aws-observability/aws-otel-collector:v0.51.0, not one of the repository collector (infra/collector)
EOF
)" 1

# No task definition at all: the rehearsal would prove nothing.
expect empty "" "infra/live/stg/env.hcl:1: [rehearse/collector] no service runs a task definition: the rehearsal read none, so it proves nothing about the collector" 1

if [ "$failures" -ne 0 ]; then
  exit 1
fi
echo "infra_collector_test: $cases cases passed"
