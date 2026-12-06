#!/usr/bin/env bash
# Tests for tools/scripts/infra-findings.sh: where it places each line of a
# log of Terragrunt, and that it names a failure of the network as one. The
# logs are recorded lines; nothing here runs Terraform or reaches a network.
#
# Usage: tools/tests/infra_findings_test.sh   (`make test-infra-findings` runs it)
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/infra-findings-test.XXXXXX")
# The path as the script sees it, which a log of Terraform holds.
tmp=$(cd "$tmp" && pwd)
trap 'rm -rf "$tmp"' EXIT

# A tree with one environment and two units, one of them of a context.
mkdir -p "$tmp/infra/live/prd/database" "$tmp/infra/live/prd/contexts/ordering"
touch "$tmp/infra/live/providers.hcl" "$tmp/infra/live/prd/env.hcl" \
  "$tmp/infra/live/prd/database/terragrunt.hcl" "$tmp/infra/live/prd/contexts/ordering/terragrunt.hcl"

failures=0
# expect <case> <log> <expected output>
expect() {
  local name="$1" log="$2" want="$3" got
  got=$(cd "$tmp" && "$root/tools/scripts/infra-findings.sh" 'terragrunt validate' infra/live/prd <<< "$log" 2>&1)
  if [ "$got" != "$want" ]; then
    printf 'FAIL %s\n--- got\n%s\n--- want\n%s\n' "$name" "$got" "$want"
    failures=$((failures + 1))
  fi
}

# A unit that is wrong: each line at its unit, a line without a unit and a
# line of a unit that has no directory at the environment, and no word about
# the network.
expect units "$(
  cat << 'EOF'
12:01:02.123 STDERR [database] terraform: Error: Unsupported argument

12:01:02.124 STDERR [contexts/ordering] terraform: Error: Missing required argument
12:01:02.125 STDERR [gone] terraform: Error: Unsupported argument
12:01:02.126 ERROR  Run failed: 3 errors occurred
EOF
)" "$(
  cat << 'EOF'
infra/live/prd/database/terragrunt.hcl:1: [terragrunt validate] [database] terraform: Error: Unsupported argument
infra/live/prd/contexts/ordering/terragrunt.hcl:1: [terragrunt validate] [contexts/ordering] terraform: Error: Missing required argument
infra/live/prd/env.hcl:1: [terragrunt validate] [gone] terraform: Error: Unsupported argument
infra/live/prd/env.hcl:1: [terragrunt validate] Run failed: 3 errors occurred
EOF
)"

# The registry cannot be reached: the lines stay at their unit, and the last
# finding says that the network failed.
expect network "$(
  cat << 'EOF'
12:01:02.123 STDERR [database] terraform: Error: Failed to query available provider packages
12:01:02.124 STDERR [database] terraform: Could not retrieve the list of available versions for provider hashicorp/aws: could not query provider registry for registry.terraform.io/hashicorp/aws: read: connection reset by peer
EOF
)" "$(
  cat << 'EOF'
infra/live/prd/database/terragrunt.hcl:1: [terragrunt validate] [database] terraform: Error: Failed to query available provider packages
infra/live/prd/database/terragrunt.hcl:1: [terragrunt validate] [database] terraform: Could not retrieve the list of available versions for provider hashicorp/aws: could not query provider registry for registry.terraform.io/hashicorp/aws: read: connection reset by peer
infra/live/providers.hcl:1: [infra/network] Terraform could not reach the registry of the providers. That is a failure of the network, and no fault of the units: run the same command again.
EOF
)"

# A path of this machine becomes a path from the root of the repository.
expect paths "12:01:02.123 ERROR  [database] terraform: on $tmp/infra/modules/database/main.tf line 3" \
  "infra/live/prd/database/terragrunt.hcl:1: [terragrunt validate] [database] terraform: on infra/modules/database/main.tf line 3"

if [ "$failures" -ne 0 ]; then
  exit 1
fi
echo "infra_findings_test: 3 cases passed"
