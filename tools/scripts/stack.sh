#!/usr/bin/env bash
# The whole local system in Docker Compose (TPL-0017): PostgreSQL with the
# schema of every bounded context, AWS Emulator with the event bus and the
# queues, Mailpit, the stand-in for the provider of OpenID Connect, the
# services of every context, built from backend/Dockerfile, and the frontend,
# built from frontend/Dockerfile.
#
# Usage: stack.sh up       start PostgreSQL and apply every schema (db.sh up),
#                          start AWS Emulator and create the bus and the
#                          queues in it (aws.sh apply), then build and start
#                          every service of compose.yaml and wait until each
#                          one is healthy
#        stack.sh down     stop and remove the containers; the data of
#                          PostgreSQL stays
#        stack.sh build    build the images of the product: one of every
#                          context, and the frontend
#        stack.sh images   print "<service> <image>" for each of those images
#        stack.sh smoke    with PostgreSQL and AWS Emulator running (db.sh
#                          server, aws.sh server), apply every schema, create
#                          the bus and the queues, start Mailpit and the
#                          services of the product, run the smoke test
#                          against them, and stop the services that were not
#                          running before
#        stack.sh e2e      the same, with the end-to-end test in a browser
#                          (Playwright, frontend/e2e) instead of the smoke test
#        stack.sh oidc-ca  copy the certificate of the running stand-in for
#                          the provider of OpenID Connect to
#                          .cache/oidc/ca.pem, for the frontend on this host
#                          (make frontend-dev)
#        stack.sh keys     make the key pairs of the issuers of tokens of the
#                          local system, where they are missing (see below)
#        stack.sh job <context> <job>
#                          with the system running (make up), run a job of
#                          the way task once (TPL-0036): the mode job of the
#                          command of the context, in a container of the
#                          service of the context, as its schedule starts it
#                          in AWS; the status is that of the job (make job)
#        stack.sh token <context> [<person> [<roles> [<email>]]]
#                          print a token for the API of the context, which
#                          web signs for the person (someone, unless given)
#                          with the email address (<person>@example.com,
#                          unless given) and the roles (separated by commas),
#                          for a request with curl (make api-token). It lasts
#                          a minute, or the duration in LIFETIME, such as 10m.
#
# Each service publishes its port on the loopback address; compose.yaml holds
# the defaults, and a variable of each service changes its port, such as
# POSTGRES_PORT or WEB_PORT.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

# The image of the frontend installs the pnpm that mise.lock records
# (frontend/Dockerfile). Compose takes its build arguments from these
# variables (compose.yaml).
pins=$(tools/scripts/lock-pins.sh pnpm)
while IFS= read -r pin; do
  export "${pin?}"
done <<< "$pins"

# The key pairs of the issuers of the tokens with which a caller says who it
# is to an API (TPL-0030): web, which the frontend signs as, and each context
# that calls the API of another. They are made once on this machine, by the
# command apitoken of backend/, and kept in .cache/api-token/, which Git
# ignores: <issuer>.pem, the private key, and <issuer>.pub.pem, the public
# key. The services get them through the environment alone, as in AWS:
# compose.yaml reads the variables LOCAL_API_TOKEN_SIGNING_KEY_<ISSUER> and
# LOCAL_API_TOKEN_PUBLIC_KEY_<ISSUER> that keys() exports, one key each, and
# without them an API refuses to start. The checkouts on this machine share the Compose
# project: the services trust the keys of the checkout that started them.
token_dir=.cache/api-token
token_issuers=(web)
# init:remove:begin
token_issuers+=(reservation)
# init:remove:end

apitoken() {
  (cd backend && go run ./internal/platform/apitoken/cmd/apitoken "$@")
}

keys() {
  local issuer name
  apitoken keys -dir "$PWD/$token_dir" "${token_issuers[@]}"
  for issuer in "${token_issuers[@]}"; do
    name=$(printf '%s' "$issuer" | tr '[:lower:]-' '[:upper:]_')
    export "LOCAL_API_TOKEN_SIGNING_KEY_$name=$(cat "$token_dir/$issuer.pem")"
    export "LOCAL_API_TOKEN_PUBLIC_KEY_$name=$(cat "$token_dir/$issuer.pub.pem")"
  done
}

# A token of a person for the API of a context, as the frontend signs one.
token() {
  if [ -z "${1:-}" ]; then
    echo "usage: stack.sh token <context> [<person> [<roles> [<email>]]]" >&2
    exit 2
  fi
  local person=${2:-someone}
  keys
  apitoken sign -key "$PWD/$token_dir/web.pem" -issuer web -audience "$1" \
    -person "$person" -email "${4:-$person@example.com}" -roles "${3:-}" -lifetime "${LIFETIME:-1m}"
}

# The services of the product, which compose.yaml builds from this
# repository, with their images: "<service> <image>" per line. They are the
# services of the bounded contexts (backend/Dockerfile) and the frontend
# (frontend/Dockerfile). AWS Emulator is built too, from infra/local/, but it
# is a tool of the local environment, not a part of the product:
# tools/scripts/aws.sh starts it, and nothing ships it.
product_services() {
  docker compose config --format json \
    | jq -r --arg local "$PWD/infra/local/" \
      '.services | to_entries[]
       | select(.value.build != null and (.value.build.context | startswith($local) | not))
       | "\(.key) \(.value.image)"'
}

# The images of the product, once each: the API and the worker of a context
# are two services that run one image (TPL-0014).
images() {
  product_services | sort -u -k 2,2
}

built_services() {
  product_services | cut -d ' ' -f 1
}

# Build and start services (all of them without arguments), and wait until
# each one is healthy.
start() {
  if ! docker compose up --build --detach --wait --wait-timeout 120 --quiet-pull "$@"; then
    echo "stack: a service did not become healthy; its last log lines:" >&2
    docker compose ps --all >&2
    built_services | xargs docker compose logs --no-color --tail 30 >&2
    exit 1
  fi
}

# The relay and the worker need the bus and the queue when they start, so the
# emulator comes up first, and Terraform fills it before the services start.
#
# A service that calls AWS reads the CA of the emulator once, when it starts,
# and the emulator makes a new CA at every start. Compose leaves a running
# service alone when its own settings did not change, so after the emulator
# started anew, the services that mount its CA are restarted.
up() {
  local before after listed client
  local clients=()
  tools/scripts/db.sh up
  before=$(emulator_start)
  start aws
  after=$(emulator_start)
  tools/scripts/aws.sh apply
  start
  if [ "$before" != "$after" ]; then
    listed=$(emulator_clients)
    while IFS= read -r client; do
      [ -z "$client" ] || clients+=("$client")
    done <<< "$listed"
    if [ "${#clients[@]}" -gt 0 ]; then
      docker compose restart "${clients[@]}" > /dev/null
      start --no-deps "${clients[@]}"
    fi
  fi
}

# Which container of the emulator runs, and since when; empty without one.
emulator_start() {
  local container
  container=$(docker compose ps --quiet aws)
  if [ -n "$container" ]; then
    docker inspect --format '{{.Id}} {{.State.StartedAt}}' "$container"
  fi
}

# The services that mount the volume with the CA of the emulator.
emulator_clients() {
  docker compose config --format json \
    | jq -r '.services | to_entries[]
       | select(.key != "aws" and any(.value.volumes[]?; .source == "aws-emulator"))
       | .key'
}

# The base URL of a service on this host, from the port that Compose published
# for the port of its container (8080 unless given).
url_of() {
  local address
  address=$(docker compose port "$1" "${2:-8080}")
  echo "http://${address/0.0.0.0/127.0.0.1}"
}

# Run a test against the local system: with_system <function>. make has
# started PostgreSQL and AWS Emulator already (db-server, aws-server), and
# other checks use them at the same time, so this brings the schemas, the
# bus, and the queues up to date, and starts the other services without
# touching those two containers (--no-deps): Compose would recreate them when
# another checkout started them.
#
# The smoke test and the end-to-end test both do this, and in `make check-all`
# they start at the same time. Each one stops the services that it started, so
# they take turns: the second one waits for the lock of the first.
with_system() {
  local running listed service
  local services=()
  listed=$(built_services)
  while IFS= read -r service; do
    [ -z "$service" ] || services+=("$service")
  done <<< "$listed"
  # The stand-in provider, after the service that makes its certificate:
  # Compose starts the services that it is given in the order of their
  # dependencies, also with --no-deps.
  services+=(mailpit oidc-certificate oidc)
  lock
  running=$(docker compose ps --status running --services)
  started=()
  for service in "${services[@]}"; do
    if ! grep -qxF "$service" <<< "$running"; then
      started+=("$service")
    fi
  done
  trap finish EXIT
  tools/scripts/db.sh init > /dev/null
  tools/scripts/aws.sh apply
  start --no-deps "${services[@]}"
  "$@"
}

# A lock for the tests that start and stop services, in a directory that
# every checkout on this machine shares, because they share the Compose
# project too. A lock whose process is gone is taken over.
lock() {
  lock_dir="${TMPDIR:-/tmp}"
  lock_dir="${lock_dir%/}/stack.sh.lock"
  local tries=0 owner
  until mkdir "$lock_dir" 2> /dev/null; do
    owner=$(cat "$lock_dir/pid" 2> /dev/null || true)
    if [ -n "$owner" ] && ! kill -0 "$owner" 2> /dev/null; then
      rm -rf "$lock_dir"
      continue
    fi
    tries=$((tries + 1))
    if [ "$tries" -gt 4500 ]; then
      echo "stack: another stack.sh has held $lock_dir for 15 minutes; remove the directory if none runs" >&2
      exit 1
    fi
    sleep 0.2
  done
  echo "$$" > "$lock_dir/pid"
}

# Stop the services that the test started, and give the lock back;
# PostgreSQL and AWS Emulator keep running.
finish() {
  if [ "${#started[@]}" -gt 0 ]; then
    docker compose rm --stop --force "${started[@]}" > /dev/null 2>&1 || true
  fi
  rm -rf "$lock_dir"
}

# One scenario across the APIs over HTTP, and the mail that follows from it
# (backend/test/smoke). The test reads the base URL of each service from the
# environment, and signs its tokens as web, with the key of web that the
# services trust. Without a test, the system has started, and that is all
# there is to prove.
smoke() {
  if [ -z "$(find backend/test/smoke -name '*_test.go' 2> /dev/null)" ]; then
    echo "stack: every service is healthy; backend/test/smoke/ holds no smoke test to run"
    return 0
  fi
  local urls=("MAILPIT_URL=$(url_of mailpit 8025)")
  # init:remove:begin
  urls+=("FACILITY_URL=$(url_of facility)" "RESERVATION_URL=$(url_of reservation)")
  # init:remove:end
  (
    cd backend
    env "${urls[@]}" API_TOKEN_SIGNING_KEY="$LOCAL_API_TOKEN_SIGNING_KEY_WEB" \
      go test -tags smoke -count=1 -v ./test/smoke/
  )
}

# The scenarios of a person in a browser, with Playwright (frontend/e2e). The
# browser is Chromium alone, as Playwright pins it, kept in .cache/ and
# downloaded when it is missing. Without a scenario, the system has started,
# and no browser is needed. Playwright finds the files named *.spec.* and
# *.test.* (frontend/playwright.config.ts names no other).
e2e() {
  export PLAYWRIGHT_BROWSERS_PATH="$PWD/.cache/ms-playwright"
  local web mailpit
  if [ -z "$(find frontend/e2e -type f \( -name '*.spec.*' -o -name '*.test.*' \) 2> /dev/null)" ]; then
    echo "stack: every service is healthy; frontend/e2e/ holds no scenario to run"
    return 0
  fi
  web=$(url_of web 3000)
  mailpit=$(url_of mailpit 8025)
  (
    cd frontend
    # The whole browser, without the headless shell (playwright.config.ts).
    node_modules/.bin/playwright install --no-shell chromium > /dev/null
    WEB_URL=$web MAILPIT_URL=$mailpit node_modules/.bin/playwright test
  )
}

# A job of the way task once (TPL-0036). In AWS its schedule starts a task
# of the image of the context with the arguments `job <job>`, the mode that
# runs the job under its lock and ends (backend/internal/platform/job); AWS
# Emulator runs no task of ECS, so this runs that mode in a container of the
# service named after the context, its API, or its worker in a context
# without one. The container gets the environment of that service, with the
# keys of keys(), and starts no service: it needs the running system, for
# PostgreSQL. Here the container has more than the task of the job has in
# AWS, which gets the secret of the database alone and reaches no API of
# another context: a job that calls one runs here and fails there
# (docs/guides/add-a-job.md). Compose builds the image first, so the job runs
# the code of the checkout.
job() {
  local context="${1:-}" name="${2:-}" services status=0
  if [ -z "$context" ] || [ -z "$name" ]; then
    echo "usage: stack.sh job <context> <job>, such as stack.sh job reservation close-the-day" >&2
    exit 2
  fi
  services=$(docker compose config --services)
  if ! grep -qx "$context" <<< "$services"; then
    echo "stack: compose.yaml has no service $context to run the job $name in" >&2
    exit 1
  fi
  echo "stack: run the job $name of $context in a container of the service $context"
  docker compose run --rm --no-deps --build --quiet-pull "$context" job "$name" || status=$?
  if [ "$status" -ne 0 ]; then
    echo "stack: the job $name of $context ended with the status $status: read why in its lines above" >&2
    exit "$status"
  fi
  echo "stack: the job $name of $context ended with the status 0"
}

# The certificate of the stand-in provider (the service oidc-certificate of
# compose.yaml), for Node on this host. The volume keeps it from one start to
# the next, so a copy stays good until the volume is removed.
oidc_ca() {
  local ca=".cache/oidc/ca.pem"
  mkdir -p "$(dirname "$ca")"
  docker compose cp oidc:/tls/ca.pem "$ca.$$" > /dev/null 2>&1 || {
    echo "stack: cannot copy the certificate of the stand-in provider from the container of the service oidc; start the system with \`make up\`" >&2
    exit 1
  }
  mv "$ca.$$" "$ca"
}

case "${1:-}" in
  up)
    keys
    up
    ;;
  down)
    docker compose down --remove-orphans
    ;;
  build)
    built_services | xargs docker compose build --quiet
    ;;
  images)
    images
    ;;
  smoke)
    keys
    with_system smoke
    ;;
  e2e)
    keys
    with_system e2e
    ;;
  oidc-ca)
    oidc_ca
    ;;
  keys)
    keys
    ;;
  token)
    token "${@:2}"
    ;;
  job)
    keys
    job "${@:2}"
    ;;
  *)
    echo "usage: stack.sh up|down|build|images|smoke|e2e|oidc-ca|keys|token|job" >&2
    exit 2
    ;;
esac
