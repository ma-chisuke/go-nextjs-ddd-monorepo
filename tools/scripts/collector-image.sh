#!/usr/bin/env bash
# The image of the collector of OpenTelemetry (infra/collector, TPL-0035),
# built and run the way a task runs it.
#
# Usage: collector-image.sh build   build the image go-nextjs-ddd-monorepo/collector:local
#                                   with images.sh, which also checks that
#                                   the collector accepts its configuration
#        collector-image.sh test    build it, send it one span and one
#                                   metric, and check what it sent on
#
# AWS Emulator does not serve the OTLP endpoints of AWS X-Ray and Amazon
# CloudWatch, so `test` runs a stand-in of them (tools/tests/otlp-standin),
# in one network namespace without a network, where /etc/hosts sends
# xray.<region>.amazonaws.com and monitoring.<region>.amazonaws.com to the
# loopback address:
# - the stand-in answers HTTPS on port 443 with a certificate of its own,
#   and records each request;
# - the collector runs as ECS runs it in a task: as the user of the image,
#   with a read-only root file system, no Linux capability, the memory limit
#   and the variables that the modules give it, placeholder credentials, and
#   the certificate of the stand-in as the one authority that it trusts;
# - a sender posts one span and one metric to the collector, as a process of
#   the task does.
# Then it checks that the stand-in received the span at /v1/traces of xray
# and the metric at /v1/metrics of monitoring, each in protobuf compressed
# with gzip, signed with Signature Version 4 for its service and the Region,
# with a signature that is valid for the body that came, the span with the
# headers that name its log group, and that the collector logged nothing.
# This proves what the collector sends, not that AWS takes it: the first
# apply of stg shows that (docs/guides/deploy.md).
#
# It needs Docker and Go; it starts its own containers, named after its
# process, and removes them. One finding per line.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

image=go-nextjs-ddd-monorepo/collector:local
config=infra/collector/config.yaml
region=ap-northeast-1
log_group=/stg/collector-check
log_stream=spans
# What the module gives the collector of a task (infra/modules/context-service).
memory=128

finding() {
  printf '%s:1: [collector/%s] %s\n' "$config" "$1" "$2"
}

build() {
  local log
  log=$(mktemp)
  if ! tools/scripts/images.sh build collector "$image" > "$log" 2>&1; then
    finding build "the image does not build, or the collector refuses its configuration; the build said:"
    sed 's/^/    /' "$log"
    rm -f "$log"
    return 1
  fi
  rm -f "$log"
}

# wait_for <seconds> <command>...: run the command once a second until it
# succeeds.
wait_for() {
  local seconds="$1"
  shift
  while ! "$@" 2> /dev/null; do
    seconds=$((seconds - 1))
    [ "$seconds" -gt 0 ] || return 1
    sleep 1
  done
}

has_request() {
  [ -f "$work/requests.jsonl" ] && jq -e --arg path "$1" 'select(.path == $path)' "$work/requests.jsonl" > /dev/null
}

# check_request <path> <service> <field that holds the data> <name of the data>
check_request() {
  local path="$1" service="$2" holds="$3" what="$4" host problems
  host="$service.$region.amazonaws.com"
  problems=$(jq -r -s --arg path "$path" --arg host "$host" --arg service "$service" --arg region "$region" \
    --arg holds "$holds" --arg group "$log_group" --arg stream "$log_stream" '
    [.[] | select(.path == $path)] as $requests
    | if ($requests | length) == 0 then "nothing came to \($path)" else
      $requests[] | [
        (select(.method != "POST") | "the method is \(.method), not POST"),
        (select(.host != $host) | "the host is \(.host), not \($host)"),
        (select(.content_type != "application/x-protobuf") | "the content type is \(.content_type), not application/x-protobuf"),
        (select(.content_encoding != "gzip") | "the body is not compressed with gzip"),
        (select(.service != $service or .region != $region) | "the signature is for \(.service) in \(.region), not \($service) in \($region)"),
        (select(.signature != "valid") | "the signature is not valid: \(.signature)"),
        (select(.[$holds] | not) | "the body does not hold what the sender sent"),
        (select($service == "xray" and (.log_group != $group or .log_stream != $stream))
          | "the log group and stream are \(.log_group) and \(.log_stream), not \($group) and \($stream)")
      ] | .[]
    end' "$work/requests.jsonl")
  if [ -n "$problems" ]; then
    while IFS= read -r problem; do
      finding "$service" "the $what that the collector sent to $host$path: $problem"
    done <<< "$problems"
    return 1
  fi
}

cleanup() {
  docker rm --force "$standin" "$collector" > /dev/null 2>&1 || true
  rm -rf "$work"
}

test_image() {
  local secret status=0 logged
  build || return 1

  work=$(mktemp -d)
  standin="collector-check-$$-standin"
  collector="collector-check-$$-collector"
  trap cleanup EXIT
  # The stand-in runs in the image of the collector, which holds no more
  # than a static binary needs, for the platform of that image.
  (cd tools && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$work/otlp-standin" ./tests/otlp-standin)
  chmod 755 "$work"
  # Placeholder credentials: the stand-in verifies the signature with the
  # same secret.
  secret="check-$$-$RANDOM"

  docker run --detach --name "$standin" --platform linux/amd64 --network none \
    --add-host "xray.$region.amazonaws.com:127.0.0.1" --add-host "monitoring.$region.amazonaws.com:127.0.0.1" \
    --user "$(id -u):$(id -g)" --volume "$work:/work" --entrypoint /work/otlp-standin \
    "$image" serve -dir /work -region "$region" -secret "$secret" > /dev/null
  if ! wait_for 30 test -s "$work/ca.pem"; then
    finding standin "the stand-in of the endpoints did not start; its log:"
    docker logs "$standin" 2>&1 | sed 's/^/    /'
    return 1
  fi
  # The collector reads the certificate as the user of its image.
  chmod 644 "$work/ca.pem"

  docker run --detach --name "$collector" --platform linux/amd64 --network "container:$standin" \
    --read-only --cap-drop ALL --memory "${memory}m" \
    --env AWS_REGION="$region" --env AWS_ACCESS_KEY_ID=AKIDCOLLECTORCHECK --env AWS_SECRET_ACCESS_KEY="$secret" \
    --env SPANS_LOG_GROUP="$log_group" --env SPANS_LOG_STREAM="$log_stream" \
    --env GOMEMLIMIT="$((memory * 8 / 10))MiB" --env SSL_CERT_FILE=/work/ca.pem \
    --volume "$work:/work:ro" "$image" > /dev/null

  if ! docker run --rm --platform linux/amd64 --network "container:$standin" --user "$(id -u):$(id -g)" \
    --volume "$work:/work:ro" --entrypoint /work/otlp-standin "$image" send -wait 60s > "$work/send.log" 2>&1; then
    finding receive "the collector did not take a span and a metric over OTLP at 127.0.0.1:4318; the sender said:"
    sed 's/^/    /' "$work/send.log"
    finding receive "the log of the collector:"
    docker logs "$collector" 2>&1 | sed 's/^/    /'
    return 1
  fi

  # The collector sends the spans of five seconds together.
  wait_for 30 has_request /v1/traces || true
  wait_for 30 has_request /v1/metrics || true
  [ -f "$work/requests.jsonl" ] || : > "$work/requests.jsonl"
  check_request /v1/traces xray holds_span span || status=1
  check_request /v1/metrics monitoring holds_metric metric || status=1

  # A collector in good health logs nothing, also when it stops.
  docker stop --time 10 "$collector" > /dev/null
  logged=$(docker logs "$collector" 2>&1)
  if [ -n "$logged" ]; then
    finding log "a collector in good health logs nothing, but this one logged:"
    printf '%s\n' "$logged" | sed 's/^/    /'
    status=1
  fi
  return "$status"
}

case "${1:-}" in
  build)
    build
    ;;
  test)
    test_image
    ;;
  *)
    echo "usage: collector-image.sh build|test" >&2
    exit 2
    ;;
esac
