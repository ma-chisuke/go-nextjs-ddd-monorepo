#!/usr/bin/env bash
# What Terragrunt and Terraform printed, as findings: without the time and the
# level of each line, with paths from the root of the repository, and with a
# place in front. The place is the unit that the line names, where Terragrunt
# put the unit in brackets at its start, and otherwise the environment.
#
# A run fails for two kinds of reasons: the units are wrong, or Terraform
# could not reach the registry of the providers. The lines look alike, so the
# last finding says so when the log holds a failure of the network: the units
# are then not at fault, and a second run may pass.
#
# Usage: infra-findings.sh <rule> <directory of the environment> < log
#
# Run from the root of the repository.
set -euo pipefail

rule="$1"
environment="${2%/}"
live=$(dirname "$environment")

log=$(sed -E -e '/^[[:space:]]*$/d' \
  -e 's/^[0-9:.]+ (ERROR|WARN|INFO|STDERR|STDOUT) +//' \
  -e "s|$PWD/||g")

while IFS= read -r line; do
  [ -n "$line" ] || continue
  place="$environment/env.hcl"
  if [[ $line =~ ^\[([A-Za-z0-9_/.-]+)\] ]] && [ -f "$environment/${BASH_REMATCH[1]}/terragrunt.hcl" ]; then
    place="$environment/${BASH_REMATCH[1]}/terragrunt.hcl"
  fi
  printf '%s:1: [%s] %s\n' "$place" "$rule" "$line"
done <<< "$log"

# What Terraform and Go print when the registry cannot be reached.
network='could not query provider registry|Failed to query available provider packages|could not connect to registry|connection reset by peer|TLS handshake timeout|no such host|i/o timeout|context deadline exceeded|network is unreachable'
if grep -qE "$network" <<< "$log"; then
  printf '%s:1: [infra/network] Terraform could not reach the registry of the providers. That is a failure of the network, and no fault of the units: run the same command again.\n' "$live/providers.hcl"
fi
