#!/usr/bin/env bash
# Tests for tools/scripts/schema-remote.sh: that it runs the check again when
# a schema did not come, names that failure when it stays, and fails at once
# for a file that breaks the schema. A stand-in takes the place of
# check-jsonschema; nothing here reaches a network.
#
# Usage: tools/tests/schema_remote_test.sh   (`make test-schema-remote` runs it)
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/schema-remote-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# The stand-in counts its runs in $tmp/runs. It fails with the words of a
# download that failed for the first $DOWNLOADS runs, and then ends as $THEN
# says: `ok`, or `finding`, as for a file that breaks the schema.
mkdir "$tmp/bin"
cat > "$tmp/bin/check-jsonschema" << 'EOF'
#!/usr/bin/env bash
runs=$(($(cat "$RUNS" 2> /dev/null || echo 0) + 1))
echo "$runs" > "$RUNS"
if [ "$runs" -le "${DOWNLOADS:-0}" ]; then
  echo 'Error: Unexpected Error building schema validator'
  echo 'FailedDownloadError: got response with status=429, retries exhausted'
  exit 1
fi
if [ "${THEN:-ok}" = finding ]; then
  echo 'Schema validation errors were encountered.'
  echo "  mise.toml::\$.tools: 3 is not of type 'object'"
  exit 1
fi
echo 'ok -- validation done'
EOF
chmod +x "$tmp/bin/check-jsonschema"

failures=0
url=https://example.com/schema.json
finding="mise.toml:1: [schema/network] check-jsonschema could not fetch $url, or a schema that it refers to, in 3 tries. That is a failure of the network, and no fault of the file: run the same command again."

# expect <case> <files> <status> <runs> <last line of the output> [VAR=value]...
expect() {
  local name="$1" files="$2" want_status="$3" want_runs="$4" want_last="$5" out status runs last
  shift 5
  rm -f "$tmp/runs"
  out=$(printf '%s' "$files" | env PATH="$tmp/bin:$PATH" RUNS="$tmp/runs" SCHEMA_REMOTE_WAITS='0 0' "$@" \
    "$root/tools/scripts/schema-remote.sh" "$url" 2>&1)
  status=$?
  runs=$(cat "$tmp/runs" 2> /dev/null || echo 0)
  last=$(tail -n 1 <<< "$out")
  if [ "$status" != "$want_status" ] || [ "$runs" != "$want_runs" ] || [ "$last" != "$want_last" ]; then
    printf 'FAIL %s\n--- got: status %s, %s runs, last line\n%s\n--- want: status %s, %s runs, last line\n%s\n' \
      "$name" "$status" "$runs" "$last" "$want_status" "$want_runs" "$want_last"
    failures=$((failures + 1))
  fi
}

# A file that follows the schema: one run.
expect passes $'mise.toml\n' 0 1 'ok -- validation done'

# No file to check: check-jsonschema does not run.
expect nothing '' 0 0 ''

# The schema comes at the third try: the check passes.
expect retried $'mise.toml\n' 0 3 'ok -- validation done' DOWNLOADS=2

# The schema never comes: three tries, and the last finding names the network.
expect network $'mise.toml\n' 1 3 "$finding" DOWNLOADS=9

# A file that breaks the schema fails at once, without a word about the network.
expect finding $'mise.toml\n' 1 1 "  mise.toml::\$.tools: 3 is not of type 'object'" THEN=finding

# A file that breaks the schema, seen after a try that got no schema.
expect late $'mise.toml\n' 1 2 "  mise.toml::\$.tools: 3 is not of type 'object'" DOWNLOADS=1 THEN=finding

# With no wait named, one try.
expect once $'mise.toml\n' 1 1 "${finding/in 3 tries/in 1 tries}" DOWNLOADS=9 SCHEMA_REMOTE_WAITS=

if [ "$failures" -ne 0 ]; then
  echo "schema-remote: $failures cases failed"
  exit 1
fi
echo "schema-remote: 7 cases passed"
