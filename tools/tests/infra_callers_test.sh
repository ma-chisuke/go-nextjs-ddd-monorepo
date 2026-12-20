#!/usr/bin/env bash
# Tests for tools/scripts/infra-callers.sh: the rules on port 8080 of the
# security groups of the tasks against the lists of infra/callers/. The groups
# and the rules are what AWS Emulator held after the rehearsal of the sample
# contexts; nothing here runs Terraform or reaches the emulator.
#
# Usage: tools/tests/infra_callers_test.sh   (`make test-infra-callers` runs it)
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/infra-callers-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# The lists of the samples, and the units of stg that create rules.
mkdir -p "$tmp/infra/callers" "$tmp/infra/live/stg/platform" "$tmp/infra/live/stg/web" \
  "$tmp/infra/live/stg/contexts/facility" "$tmp/infra/live/stg/contexts/notification" \
  "$tmp/infra/live/stg/contexts/reservation"
touch "$tmp/infra/live/stg/env.hcl" "$tmp/infra/live/stg/platform/terragrunt.hcl" \
  "$tmp/infra/live/stg/web/terragrunt.hcl" "$tmp/infra/live/stg/contexts/facility/terragrunt.hcl" \
  "$tmp/infra/live/stg/contexts/notification/terragrunt.hcl" \
  "$tmp/infra/live/stg/contexts/reservation/terragrunt.hcl"
printf '{"apis": []}\n' > "$tmp/infra/callers/facility.gen.json"
printf '{"apis": []}\n' > "$tmp/infra/callers/notification.gen.json"
printf '{"apis": ["facility"]}\n' > "$tmp/infra/callers/reservation.gen.json"
printf '{"apis": ["facility", "reservation"]}\n' > "$tmp/infra/callers/web.gen.json"

tab=$(printf '\t')
groups=$(
  cat << 'EOF'
sg-0ec stg-services
sg-0f0 stg-notification
sg-0f2 stg-facility
sg-0fe stg-reservation
sg-10c stg-web
EOF
)
# The rules of the samples, as the units applied them: HTTPS of the services
# to the endpoints and to Amazon S3, PostgreSQL of each context, the calls of
# the lists, the load balancer in front of web, and HTTPS of web to the
# provider of OpenID Connect.
rules=$(
  cat << 'EOF'
sg-0ec egress tcp 443 443 - - - pl-cadbbe15 stg/platform
sg-0ec egress tcp 443 443 sg-0a7 - - - stg/platform
sg-0f2 egress tcp 5432 5432 sg-0e4 - - - stg/contexts/facility
sg-0f0 egress tcp 5432 5432 sg-0e4 - - - stg/contexts/notification
sg-0fe egress tcp 8080 8080 sg-0f2 - - - stg/contexts/reservation
sg-0f2 ingress tcp 8080 8080 sg-0fe - - - stg/contexts/reservation
sg-0fe egress tcp 5432 5432 sg-0e4 - - - stg/contexts/reservation
sg-0fe ingress tcp 8080 8080 sg-10c - - - stg/web
sg-0f2 ingress tcp 8080 8080 sg-10c - - - stg/web
sg-10c egress tcp 8080 8080 sg-0fe - - - stg/web
sg-10c egress tcp 8080 8080 sg-0f2 - - - stg/web
sg-10c ingress tcp 3000 3000 sg-10a - - - stg/web
sg-10c egress tcp 443 443 - 0.0.0.0/0 - - stg/web
EOF
)

cases=0
failures=0
# expect <case> <groups> <rules> <expected output> <expected status>
expect() {
  local name="$1" got status
  cases=$((cases + 1))
  tr ' ' "$tab" <<< "$2" > "$tmp/groups"
  tr ' ' "$tab" <<< "$3" > "$tmp/rules"
  got=$(cd "$tmp" && "$root/tools/scripts/infra-callers.sh" infra/live/stg groups rules 2>&1)
  status=$?
  if [ "$got" != "$4" ] || [ "$status" -ne "$5" ]; then
    printf 'FAIL %s (status %s, want %s)\n--- got\n%s\n--- want\n%s\n' "$name" "$status" "$5" "$got" "$4"
    failures=$((failures + 1))
  fi
}

# without <pattern> <rules>: the rules without the lines that match.
without() {
  grep -v -e "$1" <<< "$2"
}

# The rules of the samples match their lists.
expect samples "$groups" "$rules" "" 0

# The rule that every task had before TPL-0033: the group of the services
# accepts 8080 from itself, and sends to it.
expect services "$groups" "$rules
sg-0ec ingress tcp 8080 8080 sg-0ec - - - stg/platform
sg-0ec egress tcp 8080 8080 sg-0ec - - - stg/platform" "$(
  cat << 'EOF'
infra/live/stg/platform/terragrunt.hcl:1: [rehearse/callers] a rule lets stg-services accept port 8080 from stg-services: stg-services is the group that every task joins, and no rule of it may name port 8080, or every task could call every API (TPL-0033)
infra/live/stg/platform/terragrunt.hcl:1: [rehearse/callers] a rule lets stg-services send to port 8080 of stg-services: stg-services is the group that every task joins, and no rule of it may name port 8080, or every task could call every API (TPL-0033)
EOF
)" 1

# A caller that no list names: Notification would call Facility.
expect unnamed "$groups" "$rules
sg-0f0 egress tcp 8080 8080 sg-0f2 - - - stg/contexts/notification
sg-0f2 ingress tcp 8080 8080 sg-0f0 - - - stg/contexts/notification" "$(
  cat << 'EOF'
infra/live/stg/contexts/notification/terragrunt.hcl:1: [rehearse/callers] a rule lets stg-notification send to port 8080 of stg-facility: infra/callers/notification.gen.json does not name the API facility (TPL-0033)
infra/live/stg/contexts/notification/terragrunt.hcl:1: [rehearse/callers] a rule lets stg-facility accept port 8080 from stg-notification: infra/callers/notification.gen.json does not name the API facility (TPL-0033)
EOF
)" 1

# A call that the list names, and that the unit did not create.
expect missing "$groups" "$(without 'sg-0fe egress tcp 8080\|sg-0f2 ingress tcp 8080 8080 sg-0fe' "$rules")" "$(
  cat << 'EOF'
infra/callers/reservation.gen.json:1: [rehearse/callers] the list names the API facility, and no rule lets stg-reservation send to port 8080 of stg-facility: the unit of reservation creates it from this list (TPL-0033)
infra/callers/reservation.gen.json:1: [rehearse/callers] the list names the API facility, and no rule lets stg-facility accept port 8080 from stg-reservation: the unit of reservation creates it from this list (TPL-0033)
EOF
)" 1

# Rules wider than the call, or to what is no caller: every protocol, a range
# of ports, an address range, a group outside the tasks, and a rule whose unit
# has no directory.
expect wide "$groups" "$rules
sg-10c egress -1 -1 -1 sg-0f2 - - - stg/web
sg-0f2 ingress tcp 8000 9000 sg-0fe - - - stg/contexts/reservation
sg-0f2 ingress tcp 8080 8080 - 10.0.0.0/16 - - stg/contexts/facility
sg-0f0 ingress tcp 8080 8080 sg-0e4 - - - -
sg-0fe egress tcp 8080 8080 - - - pl-cadbbe15 stg/gone" "$(
  cat << 'EOF'
infra/live/stg/web/terragrunt.hcl:1: [rehearse/callers] a rule lets stg-web send to port 8080 of stg-facility (protocol -1, ports -1 to -1): the list names the call, and its rule lets TCP on port 8080 through alone (TPL-0033)
infra/live/stg/contexts/reservation/terragrunt.hcl:1: [rehearse/callers] a rule lets stg-facility accept port 8080 from stg-reservation (protocol tcp, ports 8000 to 9000): the list names the call, and its rule lets TCP on port 8080 through alone (TPL-0033)
infra/live/stg/contexts/facility/terragrunt.hcl:1: [rehearse/callers] a rule lets stg-facility accept port 8080 from the address range 10.0.0.0/16: only the group of a caller may reach port 8080 of an API, and a caller only the groups of the APIs that its list names (TPL-0033)
infra/live/stg/env.hcl:1: [rehearse/callers] a rule lets stg-notification accept port 8080 from the group sg-0e4, of no caller: only the group of a caller may reach port 8080 of an API, and a caller only the groups of the APIs that its list names (TPL-0033)
infra/live/stg/env.hcl:1: [rehearse/callers] a rule lets stg-reservation send to port 8080 of the prefix list pl-cadbbe15: only the group of a caller may reach port 8080 of an API, and a caller only the groups of the APIs that its list names (TPL-0033)
EOF
)" 1

# A group that a list joins, and that the environment does not have, with
# its rules.
expect group "$(without 'stg-reservation' "$groups")" "$(without 'sg-0fe' "$rules")" "$(
  cat << 'EOF'
infra/callers/reservation.gen.json:1: [rehearse/callers] the list names the API facility, and stg has no security group stg-reservation
infra/callers/web.gen.json:1: [rehearse/callers] the list names the API reservation, and stg has no security group stg-reservation
EOF
)" 1

if [ "$failures" -ne 0 ]; then
  exit 1
fi
echo "infra_callers_test: $cases cases passed"
