#!/usr/bin/env bash
# Reports every exception of a scanner whose time has ended: an entry of
# .trivyignore.yaml with an `expired_at` that is today or earlier. Trivy no
# longer applies such an entry, so it accepts nothing and only looks as if it
# did. One finding per line.
#
# Usage: scanner-exceptions.sh <file>...
#   TODAY  the day to compare with, as YYYY-MM-DD (default: today in UTC,
#          which is the clock that Trivy compares with)
set -euo pipefail

[ "$#" -gt 0 ] || exit 0
today="${TODAY:-$(date -u +%Y-%m-%d)}"

awk -v today="$today" '
  /^[[:space:]]*expired_at:/ {
    day = $2
    gsub(/["\047]/, "", day)
    if (day !~ /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$/) {
      printf "%s:%d: [scanner-exceptions/date] expired_at is %s. Fix: write the day as YYYY-MM-DD\n", FILENAME, FNR, $2
      failed = 1
    } else if (day <= today) {
      printf "%s:%d: [scanner-exceptions/expired] this exception ended on %s, and Trivy no longer applies it. Fix: remove the entry. If the scan then fails, change what the finding names, or bring the case to a person (TPL-0024)\n", FILENAME, FNR, day
      failed = 1
    }
  }
  END { exit failed }
' "$@"
