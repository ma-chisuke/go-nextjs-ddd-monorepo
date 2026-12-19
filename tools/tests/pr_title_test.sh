#!/usr/bin/env bash
# Tests for tools/scripts/pr-title.sh: where the title that lint-pr-title
# checks comes from. A stand-in for gh answers in place of GitHub, so the
# test needs no network.
#
# Usage: pr_title_test.sh
set -uo pipefail

cd "$(git rev-parse --show-toplevel)" || exit 2
script=tools/scripts/pr-title.sh
failed=0
cases=0

tmp=$(mktemp -d "${TMPDIR:-/tmp}/pr-title-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# The stand-in writes its arguments to a file, prints GH_ANSWER, and exits
# with GH_STATUS.
mkdir "$tmp/bin"
cat > "$tmp/bin/gh" << 'GH'
#!/usr/bin/env bash
printf '%s\n' "$*" > "$GH_CALLED"
[ -z "${GH_ANSWER:-}" ] || printf '%s\n' "$GH_ANSWER"
exit "${GH_STATUS:-0}"
GH
chmod +x "$tmp/bin/gh"

# expect <name> <status> <output> <call of gh, or none> [<variable>=<value>...]
expect() {
  local name=$1 want_status=$2 want_output=$3 want_call=$4 output status call=none
  shift 4
  cases=$((cases + 1))
  rm -f "$tmp/called"
  output=$(env -u PR_NUMBER -u PR_TITLE -u GH_ANSWER -u GH_STATUS "$@" GH_CALLED="$tmp/called" PATH="$tmp/bin:$PATH" "$script" 2> /dev/null)
  status=$?
  [ ! -f "$tmp/called" ] || call=$(cat "$tmp/called")
  if [ "$status" != "$want_status" ] || [ "$output" != "$want_output" ] || [ "$call" != "$want_call" ]; then
    failed=$((failed + 1))
    echo "$script:1: [pr-title/test] $name: got the status $status, the output '$output', and the call of gh '$call'; the test wants $want_status, '$want_output', and '$want_call'"
  fi
}

asked='api repos/{owner}/{repo}/pulls/12 --jq .title'

expect 'a number asks GitHub for the title' 0 'feat: add orders' "$asked" \
  PR_NUMBER=12 GH_ANSWER='feat: add orders'
expect 'the title of GitHub wins over the one that was passed' 0 'feat: add orders' "$asked" \
  PR_NUMBER=12 PR_TITLE='Add orders' GH_ANSWER='feat: add orders'
expect 'a title alone is printed as it is, and GitHub is not asked' 0 'fix: keep 100%s of a title\n' none \
  PR_TITLE='fix: keep 100%s of a title\n'
expect 'a failure of gh prints no title' 2 '' "$asked" \
  PR_NUMBER=12 PR_TITLE='feat: add orders' GH_ANSWER='{"message":"Not Found"}' GH_STATUS=1
expect 'an empty answer prints no title' 2 '' "$asked" \
  PR_NUMBER=12
expect 'what is not a number does not reach gh' 2 '' none \
  PR_NUMBER='12/../../issues/3' GH_ANSWER='feat: add orders'
expect 'neither a number nor a title' 2 '' none

echo "pr-title: $((cases - failed)) of $cases cases passed"
[ "$failed" -eq 0 ]
