#!/usr/bin/env bash
# Tests for tools/scripts/check.sh: what it prints and how it exits when the
# checks pass, when one fails, and when all pass but the run is over the time
# budget, and when CHECK_FILES names nothing. A script stands in for make: it writes the status files that
# tools/scripts/task.sh writes, and takes as long as the case says.
#
# Usage: tools/tests/check_test.sh   (`make test-check` runs it)
set -uo pipefail

# The scope of the run that started this test is not the scope of its cases.
unset CHECK_FILES CHECK_SCOPE CHECK_BASE CHECK_STATE_DIR

# Under a Git hook (lefthook runs `make check` before a push), Git exports
# GIT_DIR and others. Left in place, they point the git init of the case
# no-file at the real repository: from a worktree, where GIT_DIR is an
# absolute path, it marks the shared repository as bare.
while IFS= read -r variable; do
  unset "$variable"
done < <(git rev-parse --local-env-vars)

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/check-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# The stand-in for make: STATUSES holds one "<name> <status> <seconds>" per
# line, SLEEP the seconds that the run takes, and CODE its exit status.
cat > "$tmp/make" << 'EOF'
#!/usr/bin/env bash
while read -r name status seconds; do
  [ -z "$name" ] || printf '%s %s\n' "$status" "$seconds" > "$CHECK_STATE_DIR/$name.status"
done <<< "$STATUSES"
sleep "$SLEEP"
exit "$CODE"
EOF
chmod +x "$tmp/make"

failures=0
# expect <case> <budget> <sleep> <exit code of make> <statuses> <exit code> <text>...
# The output must hold every text; a text that starts with "!" must be absent.
expect() {
  local name="$1" budget="$2" seconds="$3" code="$4" statuses="$5" want_code="$6" output got text
  shift 6
  mkdir -p "$tmp/$name"
  output=$(cd "$tmp/$name" && MAKE="$tmp/make" STATUSES="$statuses" SLEEP="$seconds" CODE="$code" \
    "$root/tools/scripts/check.sh" check "$budget" target 2>&1)
  got=$?
  if [ "$got" != "$want_code" ]; then
    printf 'FAIL %s: exit %s (want %s)\n%s\n' "$name" "$got" "$want_code" "$output"
    failures=$((failures + 1))
  fi
  for text in "$@"; do
    if [ "${text#!}" != "$text" ]; then
      [[ $output != *"${text#!}"* ]] && continue
    else
      [[ $output == *"$text"* ]] && continue
    fi
    printf 'FAIL %s: the output must %s\n%s\n' "$name" "${text/#!/not hold: }" "$output"
    failures=$((failures + 1))
  done
}

statuses=$'lint-a ok 1\nlint-slow ok 65\ntest-b ok 32\nlint-c ok 40\nlint-d ok 2'

expect passes 60 0 0 "$statuses" 0 \
  "check: 5 passed, 0 failed in " "(budget 60s)" "!over the time budget"

expect fails 60 0 2 $'lint-a ok 1\nlint-b FAIL 3' 1 \
  "check: 1 passed, 1 failed in " "fix the findings above" "!over the time budget"

# All passed, and the run took longer than the budget: the message says so,
# names the three slowest checks with their seconds, slowest first, and says
# what to do on a busy machine before it says to move a check.
expect over-budget 1 2 0 "$statuses" 1 \
  "check: 5 passed, 0 failed in " \
  "every check passed, but the run took " "over the time budget of 1s" \
  "The slowest: lint-slow 65s, lint-c 40s, test-b 32s." \
  "if the machine is busy (load average: " "run the same command again" \
  "move it to check-all (docs/adr/template/TPL-0023)" \
  "!fix the findings above"

expect no-budget 0 2 0 "$statuses" 0 "check: 5 passed, 0 failed in " "!budget"

# A path of CHECK_FILES that names nothing: one finding, and no target runs.
mkdir -p "$tmp/no-file"
git -C "$tmp/no-file" init --quiet
output=$(cd "$tmp/no-file" && CHECK_FILES=missing.sh MAKE="$tmp/make" STATUSES="$statuses" SLEEP=0 CODE=0 \
  "$root/tools/scripts/check.sh" check 60 target 2>&1)
got=$?
if [ "$got" != 1 ] || [[ $output != *"[check/no-file] CHECK_FILES names 'missing.sh'"* ]] || [[ $output == *passed* ]]; then
  printf 'FAIL no-file: exit %s (want 1), one finding check/no-file, and no summary\n%s\n' "$got" "$output"
  failures=$((failures + 1))
fi

if [ "$failures" -ne 0 ]; then
  exit 1
fi
echo "check_test: 5 cases passed"
