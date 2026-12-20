#!/usr/bin/env bash
# Tests for tools/scripts/infra-egress.sh: the rules of the security groups of
# the tasks that name an address outside the VPC. The groups and the rules are
# those of the rehearsal of the sample contexts, with the NAT gateway in place
# and the HTTPS of the web tasks; nothing here runs Terraform or reaches the
# emulator.
#
# Usage: tools/tests/infra_egress_test.sh   (`make test-infra-egress` runs it)
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/infra-egress-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# The units of stg that create rules.
mkdir -p "$tmp/infra/live/stg/platform" "$tmp/infra/live/stg/web" \
  "$tmp/infra/live/stg/contexts/facility" "$tmp/infra/live/stg/contexts/notification" \
  "$tmp/infra/live/stg/contexts/reservation"
touch "$tmp/infra/live/stg/env.hcl" "$tmp/infra/live/stg/platform/terragrunt.hcl" \
  "$tmp/infra/live/stg/web/terragrunt.hcl" "$tmp/infra/live/stg/contexts/facility/terragrunt.hcl" \
  "$tmp/infra/live/stg/contexts/notification/terragrunt.hcl" \
  "$tmp/infra/live/stg/contexts/reservation/terragrunt.hcl"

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
# The rules of the samples: HTTPS of the services to the endpoints and to
# Amazon S3, PostgreSQL of each context, the calls, the load balancer in
# front of web, and HTTPS of web to the provider of OpenID Connect.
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
  got=$(cd "$tmp" && "$root/tools/scripts/infra-egress.sh" infra/live/stg groups rules 2>&1)
  status=$?
  if [ "$got" != "$4" ] || [ "$status" -ne "$5" ]; then
    printf 'FAIL %s (status %s, want %s)\n--- got\n%s\n--- want\n%s\n' "$name" "$status" "$5" "$got" "$4"
    failures=$((failures + 1))
  fi
}

# The rules of the samples hold.
expect samples "$groups" "$rules" "" 0

# A context that reaches the internet: HTTPS to any address, an address range
# of the VPC on PostgreSQL, IPv6, and a prefix list.
expect context "$groups" "$rules
sg-0f0 egress tcp 443 443 - 0.0.0.0/0 - - stg/contexts/notification
sg-0f2 egress tcp 5432 5432 - 10.0.0.0/16 - - stg/contexts/facility
sg-0fe egress tcp 443 443 - - ::/0 - stg/contexts/reservation
sg-0fe egress tcp 443 443 - - - pl-cadbbe15 stg/contexts/reservation" "$(
  cat << 'EOF'
infra/live/stg/contexts/notification/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-notification send to the address range 0.0.0.0/0: a context reaches no address outside the VPC, though the private subnets have a route to the internet through a NAT gateway; it reaches the AWS services through the endpoints (TPL-0014, TPL-0030)
infra/live/stg/contexts/facility/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-facility send to the address range 10.0.0.0/16 (protocol tcp, ports 5432 to 5432): a context reaches no address outside the VPC, though the private subnets have a route to the internet through a NAT gateway; it reaches the AWS services through the endpoints (TPL-0014, TPL-0030)
infra/live/stg/contexts/reservation/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-reservation send to the address range ::/0: a context reaches no address outside the VPC, though the private subnets have a route to the internet through a NAT gateway; it reaches the AWS services through the endpoints (TPL-0014, TPL-0030)
infra/live/stg/contexts/reservation/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-reservation send to the prefix list pl-cadbbe15: a context reaches no address outside the VPC, though the private subnets have a route to the internet through a NAT gateway; it reaches the AWS services through the endpoints (TPL-0014, TPL-0030)
EOF
)" 1

# The web tasks with more than HTTPS: every protocol, another port, IPv6,
# and an address range narrower than every address on another port.
expect web "$groups" "$rules
sg-10c egress -1 -1 -1 - 0.0.0.0/0 - - stg/web
sg-10c egress tcp 80 80 - 0.0.0.0/0 - - stg/web
sg-10c egress tcp 443 443 - - ::/0 - stg/web
sg-10c egress udp 53 53 - 192.0.2.0/24 - - -" "$(
  cat << 'EOF'
infra/live/stg/web/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-web send to the address range 0.0.0.0/0 (protocol -1, ports -1 to -1): stg-web may send TCP on port 443 to 0.0.0.0/0 for the provider of OpenID Connect, and nothing else outside the VPC (TPL-0030)
infra/live/stg/web/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-web send to the address range 0.0.0.0/0 (protocol tcp, ports 80 to 80): stg-web may send TCP on port 443 to 0.0.0.0/0 for the provider of OpenID Connect, and nothing else outside the VPC (TPL-0030)
infra/live/stg/web/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-web send to the address range ::/0: stg-web may send TCP on port 443 to 0.0.0.0/0 for the provider of OpenID Connect, and nothing else outside the VPC (TPL-0030)
infra/live/stg/env.hcl:1: [rehearse/egress] a rule lets stg-web send to the address range 192.0.2.0/24 (protocol udp, ports 53 to 53): stg-web may send TCP on port 443 to 0.0.0.0/0 for the provider of OpenID Connect, and nothing else outside the VPC (TPL-0030)
EOF
)" 1

# The group that every task joins, beyond the prefix list of Amazon S3, and a
# group of the tasks that accepts an address range.
expect services "$groups" "$rules
sg-0ec egress tcp 443 443 - 0.0.0.0/0 - - stg/platform
sg-0ec egress tcp 80 80 - - - pl-cadbbe15 stg/platform
sg-10c ingress tcp 3000 3000 - 0.0.0.0/0 - - stg/web" "$(
  cat << 'EOF'
infra/live/stg/platform/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-services send to the address range 0.0.0.0/0: stg-services is the group that every task joins, and reaches outside the VPC the prefix list of Amazon S3 on HTTPS alone (TPL-0014)
infra/live/stg/platform/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-services send to the prefix list pl-cadbbe15 (protocol tcp, ports 80 to 80): stg-services is the group that every task joins, and reaches outside the VPC the prefix list of Amazon S3 on HTTPS alone (TPL-0014)
infra/live/stg/web/terragrunt.hcl:1: [rehearse/egress] a rule lets stg-web accept the address range 0.0.0.0/0 (protocol tcp, ports 3000 to 3000): a task accepts what its security groups name, and nothing from an address range: the load balancer is the one entry (TPL-0014)
EOF
)" 1

# A rule of a group that the file of the groups does not name, such as that
# of the load balancer, is not this script's concern.
expect other "$groups" "$rules
sg-10a ingress tcp 443 443 - 0.0.0.0/0 - - stg/web" "" 0

if [ "$failures" -ne 0 ]; then
  exit 1
fi
echo "infra_egress_test: $cases cases passed"
