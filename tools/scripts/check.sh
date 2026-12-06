#!/usr/bin/env bash
# Run a set of make targets in parallel, then print one summary line and
# enforce the time budget.
#
# Usage: check.sh <label> <budget seconds, 0 for none> <target>...
set -uo pipefail

label="$1"
budget="$2"
shift 2

# One finding for a path of CHECK_FILES that names nothing, and not one for
# each target.
if [ -n "${CHECK_FILES:-}" ] && ! "$(dirname "$0")/files.sh" --request >&2; then
  exit 1
fi

state_dir=.cache/check
export CHECK_STATE_DIR="$state_dir"
mkdir -p "$state_dir"
# Forget the results of the previous run.
find "$state_dir" -maxdepth 1 -type f \( -name '*.status' -o -name '*.log' \) -delete
rmdir "$state_dir/.print.lock" 2> /dev/null || true

start=$(date +%s)
"${MAKE:-make}" --no-print-directory --keep-going --jobs "${JOBS:-8}" "$@" 2> "$state_dir/make.stderr"
code=$?
elapsed=$(($(date +%s) - start))

passed=$(cat "$state_dir"/*.status 2> /dev/null | grep -c '^ok' || true)
failed=$(cat "$state_dir"/*.status 2> /dev/null | grep -c '^FAIL' || true)

if [ "$code" -ne 0 ] && [ "$failed" -eq 0 ]; then
  # make itself failed (for example, a missing target). Show why.
  cat "$state_dir/make.stderr" >&2
fi

summary="$label: $passed passed, $failed failed in ${elapsed}s"
if [ "$budget" -gt 0 ]; then
  summary="$summary (budget ${budget}s)"
fi
echo "$summary"

if [ "$code" -ne 0 ]; then
  echo "$label: fix the findings above and run the same command again. \`make fmt\` fixes formatting." >&2
  exit 1
fi
if [ "$budget" -gt 0 ] && [ "$elapsed" -gt "$budget" ]; then
  # Every check passed, and the run was slow. A busy machine is the usual
  # cause, and then no check is to move: name the slowest checks and the load
  # of the machine, so that the reader can tell the two cases apart.
  slowest=$(for file in "$state_dir"/*.status; do
    read -r _ seconds < "$file" && printf '%s %s\n' "$seconds" "$(basename "$file" .status)"
  done | sort -k1,1nr -k2,2 | head -3 | awk '{ printf "%s%s %ss", separator, $2, $1; separator = ", " }')
  load=$(uptime 2> /dev/null | sed -n 's/.*load averages\{0,1\}: *//p')
  echo "$label: every check passed, but the run took ${elapsed}s, over the time budget of ${budget}s. The slowest: ${slowest:-unknown}." >&2
  echo "$label: if the machine is busy (load average: ${load:-unknown}), run the same command again. If a check is this slow on a quiet machine, move it to check-all (docs/adr/template/TPL-0023)." >&2
  exit 1
fi
