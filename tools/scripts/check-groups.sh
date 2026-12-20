#!/usr/bin/env bash
# The groups of checks that CI runs on runners of their own (Makefile,
# TPL-0018): each group names slow checks that exist, no check is in two
# groups, and the workflow starts a job for exactly the groups. A check that
# is in a group and in no job of CI would never run there, and nothing else
# would say so.
#
# Usage: check-groups.sh <workflow> "<slow checks>" [<group>=<checks>]...
#        (`make lint-check-groups` passes them)
#
# A workflow that never names CHECK_GROUP runs every check in one job, which
# is what a project does that wants to pay for one runner: its jobs are not
# compared.
set -uo pipefail

workflow="$1"
slow=" $2 "
shift 2

failed=0
finding() {
  printf '%s: [%s] %s\n' "$1" "$2" "$3"
  failed=1
}

# Where a group is declared, as file:line, for a finding.
declared() {
  local at
  at=$(grep -n "^CHECK_GROUP_$1 *[:+]*=" Makefile make/*.mk 2> /dev/null | head -1 | cut -d: -f1,2)
  printf '%s' "${at:-Makefile:1}"
}

groups=""
seen=" "
for pair in "$@"; do
  group="${pair%%=*}"
  checks="${pair#*=}"
  groups="$groups $group"
  at=$(declared "$group")
  if [ "$group" = rest ]; then
    finding "$at" check-groups/reserved-name "rest is the group of every check that no group names, and cannot be declared. Fix: give the group another name."
  fi
  if [ -z "${checks// /}" ]; then
    finding "$at" check-groups/empty "the group $group names no check, so its job in CI would run nothing. Fix: list its checks in CHECK_GROUP_$group, or remove the group from CHECK_GROUPS."
  fi
  for check in $checks; do
    case "$slow" in
      *" $check "*) ;;
      *) finding "$at" check-groups/unknown-check "the group $group names $check, which is not a check of CHECK_ALL_TARGETS, so its job in CI would not run it. Fix: correct the name, or register the check in CHECK_ALL_TARGETS." ;;
    esac
    case "$seen" in
      *" $check "*) finding "$at" check-groups/twice "the check $check is in two groups, so CI would run it twice. Fix: keep it in one group." ;;
    esac
    seen="$seen$check "
  done
done

if [ -f "$workflow" ] && grep -q 'CHECK_GROUP' "$workflow"; then
  # The entries of the matrix `group:`, with the line of each.
  entries=$(awk '
    /^[[:space:]]*group:[[:space:]]*$/ { inside = 1; next }
    inside && /^[[:space:]]*#/ { next }
    inside && /^[[:space:]]*-[[:space:]]/ { name = $0; sub(/^[[:space:]]*-[[:space:]]*/, "", name); sub(/[[:space:]]*(#.*)?$/, "", name); print NR, name; next }
    inside && /[^[:space:]]/ { inside = 0 }
  ' "$workflow")
  header=$(grep -n '^[[:space:]]*group:[[:space:]]*$' "$workflow" | head -1 | cut -d: -f1)
  # The names alone, between spaces.
  named=" $(printf '%s\n' "$entries" | cut -d' ' -f2 | tr '\n' ' ')"
  for group in $groups rest; do
    case "$named" in
      *" $group "*) ;;
      *)
        finding "$workflow:${header:-1}" check-groups/not-in-ci "no job of CI runs the group $group, so its checks would never run there. Fix: add $group to the matrix \`group\` of the job that runs \`make check-all\`."
        ;;
    esac
  done
  while read -r line name; do
    [ -n "$name" ] || continue
    case " $groups rest " in
      *" $name "*) ;;
      *) finding "$workflow:$line" check-groups/unknown-group "the matrix names the group $name, which \`make check-groups\` does not list, so its job would fail. Fix: remove it, or declare the group in CHECK_GROUPS." ;;
    esac
  done <<< "$entries"
fi

exit "$failed"
