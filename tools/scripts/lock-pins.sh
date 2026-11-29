#!/usr/bin/env bash
# Print what mise.lock records for a tool on Linux, as the build arguments of
# the image that installs the tool: the file of its release and the SHA-256
# of that file, for each architecture.
#
# Usage: lock-pins.sh <tool>...   (from the root of the repository)
#        tools: pgschema (db/Dockerfile), pnpm (frontend/Dockerfile)
#
# One `NAME=value` per line:
#
#   PGSCHEMA_FILE_AMD64=v1.14.1/pgschema-1.14.1-linux-amd64
#   PGSCHEMA_SHA256_AMD64=sha256:0f39...
#   PGSCHEMA_FILE_ARM64=...
#   PGSCHEMA_SHA256_ARM64=...
#
# The file is the address of the release without the part that every release
# of the tool shares. The Dockerfile writes that part itself, so an argument
# chooses a release of the project and cannot name another site.
#
# An image holds the same release of a tool as `make setup` installs, and the
# version is written once, in mise.toml: an update of the tool, which changes
# mise.toml and mise.lock, changes the image with it (TPL-0024). The
# Dockerfile checks the file against the SHA-256 (`ADD --checksum`), and
# refuses to build without the arguments.
set -euo pipefail

if [ "$#" -eq 0 ]; then
  echo "usage: lock-pins.sh <tool>...   (pgschema, pnpm)" >&2
  exit 2
fi

# pin <table of the tool> <platform> <key>: the value of the key in the table
# [tools.<table>."platforms.<platform>"] of mise.lock.
pin() {
  awk -v header="[tools.$1.\"platforms.$2\"]" -v key="$3" '
    $0 == header { found = 1; next }
    /^\[/ { found = 0 }
    found && index($0, key " = \"") == 1 {
      value = substr($0, length(key) + 5)
      sub(/"$/, "", value)
      print value
      exit
    }' mise.lock
}

for tool in "$@"; do
  case "$tool" in
    pgschema)
      table='"github:pgplex/pgschema"'
      name=PGSCHEMA
      releases=https://github.com/pgplex/pgschema/releases/download/
      ;;
    pnpm)
      table=pnpm
      name=PNPM
      releases=https://github.com/pnpm/pnpm/releases/download/
      ;;
    *)
      echo "lock-pins: no image installs the tool $tool" >&2
      exit 2
      ;;
  esac
  # The architectures as Docker names them, and the platforms as mise does.
  for arch in AMD64:linux-x64 ARM64:linux-arm64; do
    platform=${arch#*:}
    arch=${arch%%:*}
    url=$(pin "$table" "$platform" url)
    checksum=$(pin "$table" "$platform" checksum)
    if [ -z "$url" ] || [ -z "$checksum" ]; then
      echo "mise.lock:1: [lock-pins] the file records no address or no checksum of $tool for $platform. Fix: make tools-lock" >&2
      exit 1
    fi
    case "$url" in
      "$releases"*) ;;
      *)
        echo "mise.lock:1: [lock-pins] the release of $tool for $platform is at $url, not under $releases. Fix: write the new place in the Dockerfile that installs $tool, and here" >&2
        exit 1
        ;;
    esac
    printf '%s_FILE_%s=%s\n' "$name" "$arch" "${url#"$releases"}"
    printf '%s_SHA256_%s=%s\n' "$name" "$arch" "$checksum"
  done
done
