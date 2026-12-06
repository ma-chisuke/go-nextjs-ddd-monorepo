#!/usr/bin/env bash
# Validates the files that standard input names against a schema that its
# publisher serves, and tells a schema that did not come from a file that
# breaks it.
#
# check-jsonschema asks a publisher three times without a pause. A publisher
# that limits requests for a moment (HTTP 429) therefore fails the check of a
# file that is right. This script waits and runs the check again, and when the
# schema still does not come, its last finding says that the network failed.
# A file that breaks the schema fails at once.
#
# Usage: <files, one per line> | tools/scripts/schema-remote.sh <URL of the schema>
#   SCHEMA_REMOTE_WAITS  the seconds to wait before each further try
#                        (default "15 45"; empty for one try)
set -uo pipefail

url="$1"
files=()
while IFS= read -r file; do
  [ -z "$file" ] || files+=("$file")
done
[ "${#files[@]}" -gt 0 ] || exit 0

# How check-jsonschema names a download that failed, of the schema or of a
# schema that it refers to.
download='FailedDownloadError'

waits=()
read -r -a waits <<< "${SCHEMA_REMOTE_WAITS-15 45}" || true
tries=1
while :; do
  out=$(check-jsonschema --schemafile "$url" "${files[@]}" 2>&1)
  status=$?
  [ "$status" -ne 0 ] || break
  grep -q "$download" <<< "$out" || break
  [ "$tries" -le "${#waits[@]}" ] || break
  sleep "${waits[$((tries - 1))]}"
  tries=$((tries + 1))
done

printf '%s\n' "$out"
if [ "$status" -ne 0 ] && grep -q "$download" <<< "$out"; then
  printf '%s:1: [schema/network] check-jsonschema could not fetch %s, or a schema that it refers to, in %s tries. That is a failure of the network, and no fault of the file: run the same command again.\n' \
    "${files[0]}" "$url" "$tries"
fi
exit "$status"
