#!/usr/bin/env bash
# Generate the TypeScript types of the frontend from the API documents, or
# check that the generated types are up to date (TPL-0006, TPL-0007).
#
# Usage: gen-frontend.sh api [--check]    openapi-typescript, from contracts/http/
#
# api: the frontend lists the operations that it calls of each API, by
# operationId, in frontend/src/lib/api/<context>.operations.yaml (TPL-0033).
# Each list generates frontend/src/lib/api/<context>.gen.ts, the paths and
# the schemas of those operations alone: Redocly CLI cuts
# contracts/http/<context>.openapi.yaml down to the listed operations and the
# components that they use (the decorators filter-in and
# remove-unused-components), and openapi-typescript writes the types of what
# is left. So a screen that calls an operation that the list does not name
# fails the type check, and a change to such an operation changes nothing of
# the frontend. The command callers of tools/ reads the lists. Generated
# types without a list are removed.
#
# With --check nothing is written. A generated file that differs from what
# the generator writes now, that is missing, or that has no list or no
# document is a finding, and the exit status is 1.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
root=$PWD

kind="${1:?usage: gen-frontend.sh api [--check]}"
check="${2:-}"
out=frontend/src/lib/api
generator=frontend/node_modules/.bin/openapi-typescript
redocly=node_modules/.bin/redocly
status=0

finding() {
  echo "$1:1: [$2] $3 Fix: run make gen. See TPL-0007."
  status=1
}

# cut <context> <document> <output>: the document, cut down to the
# operations that the frontend lists of the API of <context>.
cut() {
  local ids
  ids=$(awk -v api="$1" '$1 == "web" && $2 == api { print $3 }' <<< "$operations" | jq -R . | jq -s -c .)
  jq -n --argjson ids "$ids" '{
    telemetry: "off",
    decorators: {
      "filter-in": {property: "operationId", value: $ids},
      "remove-unused-components": "on"
    }
  }' > "$work/$1.redocly.yaml"
  if ! REDOCLY_TELEMETRY=off REDOCLY_SUPPRESS_NOTIFICATIONS=true \
    "$redocly" bundle "$2" --config "$work/$1.redocly.yaml" --output "$3" > "$work/redocly.log" 2>&1; then
    cat "$work/redocly.log" >&2
    echo "gen-frontend.sh: Redocly CLI could not cut $2 down to the operations of $out/$1.operations.yaml" >&2
    exit 2
  fi
}

gen_api() {
  local list context document target
  # Each line: <caller> <api> <operationId>.
  operations=$(cd tools && go run ./cmd/callers -root "$root" operations)
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  for list in "$out"/*.operations.yaml; do
    [ -f "$list" ] || continue
    context=$(basename "$list" .operations.yaml)
    document="contracts/http/$context.openapi.yaml"
    target="$out/$context.gen.ts"
    if [ ! -f "$document" ]; then
      finding "$list" gen/no-document "$document does not exist, so nothing generates the types of the operations of this list."
      continue
    fi
    cut "$context" "$document" "$work/$context.openapi.yaml"
    if [ "$check" = --check ]; then
      "$generator" "$work/$context.openapi.yaml" --output "$work/$context.gen.ts" > /dev/null
      if [ ! -f "$target" ]; then
        finding "$list" gen/missing "the types of the operations of this list, $target, do not exist."
      elif ! cmp -s "$work/$context.gen.ts" "$target"; then
        finding "$target" gen/stale "the generated file is not what the generator writes from $document and $list."
      fi
    else
      "$generator" "$work/$context.openapi.yaml" --output "$target" > /dev/null
    fi
  done
  # The types of an API whose list is gone.
  for target in "$out"/*.gen.ts; do
    [ -f "$target" ] || continue
    context=$(basename "$target" .gen.ts)
    if [ ! -f "$out/$context.operations.yaml" ]; then
      if [ "$check" = --check ]; then
        finding "$target" gen/no-document "$out/$context.operations.yaml, the list of the operations that the frontend calls of the API, does not exist, so nothing generates this file."
      else
        rm -f "$target"
      fi
    fi
  done
}

case "$kind" in
  api) gen_api ;;
  *)
    echo "gen-frontend.sh: unknown kind '$kind' (use api)" >&2
    exit 2
    ;;
esac
exit "$status"
