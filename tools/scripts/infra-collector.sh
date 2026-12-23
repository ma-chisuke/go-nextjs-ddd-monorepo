#!/usr/bin/env bash
# The task definitions that the services of an environment run, and those
# that the schedules of its jobs start (TPL-0036), as its units registered
# them: each task runs the collector of OpenTelemetry beside its process, and
# the process sends to it (TPL-0035).
#
# For each task definition, it is a finding when
#   - no container is named collector,
#   - the collector is not essential, so that a task whose collector stopped
#     would run on without it, or it does not run an image of the repository
#     collector,
#   - another container does not have OTEL_EXPORTER_OTLP_ENDPOINT set to the
#     receiver of the collector, http://127.0.0.1:4318, or
#   - another container does not wait for the collector to start (dependsOn
#     with the condition START or HEALTHY), so that it could start before the
#     collector and stop after it.
# No task definition at all is a finding too: the rehearsal would prove
# nothing.
#
# The rehearsal reads the task definitions from AWS Emulator, which keeps them
# and runs no task (tools/scripts/infra.sh). A finding is at the unit that
# registered the task definition, from its tag Unit.
#
# Usage: infra-collector.sh <directory of the environment> <containers>
#   <containers>  one container a line, separated by tabs: the family of its
#                 task definition, the tag Unit of the task definition, such
#                 as stg/web, the name of the container, its image, true if
#                 it is essential, its OTEL_EXPORTER_OTLP_ENDPOINT, and the
#                 condition on which it waits for the container collector,
#                 such as START; "-" for each that it has not
#
# Run from the root of the repository. Prints the findings, and fails if there
# is one.
set -euo pipefail

environment="${1%/}"
containers="$2"

awk -F '\t' -v environment="$environment" '
  function place(unit, file, line) {
    file = live "/" unit "/terragrunt.hcl"
    if (unit != "-" && (getline line < file) >= 0) {
      close(file)
      return file
    }
    return environment "/env.hcl"
  }
  function finding(file, message) {
    printf "%s:1: [rehearse/collector] %s\n", file, message
    found = 1
  }
  BEGIN {
    live = environment
    sub(/\/[^\/]*$/, "", live)
    address = "http://127.0.0.1:4318"
  }
  NF == 0 {
    next
  }
  {
    family = $1
    if (!(family in unit)) {
      families[++count] = family
    }
    unit[family] = $2
    if ($3 == "collector") {
      collector[family] = 1
      if ($5 != "true") {
        finding(place($2), "the collector of the task definition " family " is not essential: a task whose collector stopped would run on, and lose its telemetry unseen (TPL-0035)")
      }
      if ($4 !~ /\/collector[:@]/) {
        finding(place($2), "the collector of the task definition " family " runs the image " $4 ", not one of the repository collector (infra/collector)")
      }
      next
    }
    if ($6 != address) {
      finding(place($2), "the container " $3 " of the task definition " family " does not send to the collector: OTEL_EXPORTER_OTLP_ENDPOINT is " ($6 == "-" ? "not set" : $6) ", not " address " (TPL-0035)")
    }
    if ($7 != "START" && $7 != "HEALTHY") {
      finding(place($2), "the container " $3 " of the task definition " family " does not wait for the collector to start, and could stop after it: it needs dependsOn on the container collector (TPL-0035)")
    }
  }
  END {
    if (count == 0) {
      finding(environment "/env.hcl", "no service runs a task definition: the rehearsal read none, so it proves nothing about the collector")
    }
    for (i = 1; i <= count; i++) {
      if (!(families[i] in collector)) {
        finding(place(unit[families[i]]), "the task definition " families[i] " runs no collector: every task runs the collector of OpenTelemetry as a second container (TPL-0035)")
      }
    }
    exit found
  }
' "$containers"
