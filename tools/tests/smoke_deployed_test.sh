#!/usr/bin/env bash
# Tests for tools/scripts/smoke-deployed.sh: the smoke test of an environment
# in AWS after its deployment (TPL-0035). The refusal of prd, by the script
# and by `infra.sh smoke`; the user of the run, created with a password that
# no argument of a command holds, and deleted when the run ends, also when a
# scenario fails or the password cannot be set; the users that runs which
# died left; a file of Playwright that holds the password; pnpm, and so the
# browser, started without the credentials of AWS; the inputs that a job
# hands to `infra.sh smoke`, which then reads no state; and the wait for
# the record of the sending of each mail, which counts the facts of the
# reservation whose use case succeeded, and no line of another reservation.
#
# The answers of AWS are in the form that the API References of Amazon
# Cognito (ListUsers, ListGroups) and CloudWatch Logs (FilterLogEvents) give,
# as the AWS CLI prints them; the lines of the log are those that
# usecase.ChangeWithoutResult of the backend writes. Nothing here reaches AWS,
# the network, or a browser: stand-ins for the AWS CLI, pnpm (which runs
# Playwright), curl, and sleep, first in the PATH, answer the calls of the
# script and write each call to a file. Stand-ins for Terraform and
# Terragrunt write their call and fail, so that `infra.sh smoke prd` reaches
# no state even when its refusal is broken.
#
# Usage: tools/tests/smoke_deployed_test.sh   (`make test-smoke-deployed` runs it)
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
# The cases say whether the script runs in GitHub Actions, not the place
# where this test runs: the runner of CI sets both variables.
unset GITHUB_ACTIONS RUNNER_TEMP

tmp=$(mktemp -d "${TMPDIR:-/tmp}/smoke-deployed-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

pool=ap-northeast-1_Ab12Cd34E
site=https://stg.example.com
group=/stg/notification
script="$root/tools/scripts/smoke-deployed.sh"
reservation=0b6a3c1e-5f2d-4c8a-9e7b-1d2f3a4b5c6d
other=7c1d2e3f-4a5b-4c6d-8e9f-0a1b2c3d4e5f

mkdir "$tmp/bin"
cat > "$tmp/bin/aws" << 'AWS'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$FAKE_CALLS"
# The AWS CLI has the credentials of the run.
[ "${AWS_ACCESS_KEY_ID:-}${AWS_SECRET_ACCESS_KEY:-}${AWS_SESSION_TOKEN:-}" = "${FAKE_CREDENTIALS:-}" ] \
  || printf '%s\n' "$*" >> "$FAKE_DIR/aws-without-credentials"
case "${1:-} ${2:-}" in
  "cognito-idp list-users")
    cat "$FAKE_USERS"
    ;;
  "cognito-idp list-groups")
    echo '{"Groups": [{"GroupName": "staff", "UserPoolId": "ap-northeast-1_Ab12Cd34E", "Description": "Registers rooms", "LastModifiedDate": "2026-12-21T12:00:00.000000+09:00", "CreationDate": "2026-12-21T12:00:00.000000+09:00"}]}'
    ;;
  "cognito-idp admin-create-user")
    echo '{"User": {"Username": "4b3c2d1e-0000-4000-8000-000000000001", "Enabled": true, "UserStatus": "FORCE_CHANGE_PASSWORD"}}'
    ;;
  "cognito-idp admin-set-user-password")
    # The input file that --cli-input-json names, as the CLI reads it.
    input=$(printf '%s\n' "$@" | sed -n 's|^file://||p')
    jq -r '.Password' "$input" > "$FAKE_DIR/set-password"
    jq -c 'del(.Password)' "$input" >> "$FAKE_CALLS"
    [ "${FAKE_SET_PASSWORD:-}" != fail ] || {
      echo "An error occurred (InvalidPasswordException) when calling the AdminSetUserPassword operation: Password does not conform to policy" >&2
      exit 254
    }
    ;;
  "cognito-idp admin-add-user-to-group" | "cognito-idp admin-delete-user")
    ;;
  "logs filter-log-events")
    # The answers of the polls in turn, the last one again.
    count=$(($(cat "$FAKE_DIR/polls" 2> /dev/null || echo 0) + 1))
    echo "$count" > "$FAKE_DIR/polls"
    if [ -f "$FAKE_EVENTS.$count" ]; then cat "$FAKE_EVENTS.$count"; else cat "$FAKE_EVENTS"; fi
    ;;
  *)
    echo "aws: not a call of this test: $*" >&2
    exit 2
    ;;
esac
AWS
cat > "$tmp/bin/pnpm" << 'PNPM'
#!/usr/bin/env bash
set -euo pipefail
printf 'pnpm %s\n' "$*" >> "$FAKE_CALLS"
# pnpm, and what it starts, has none of them, and nothing to ask a token with.
[ -z "${AWS_ACCESS_KEY_ID:-}${AWS_SECRET_ACCESS_KEY:-}${AWS_SESSION_TOKEN:-}${AWS_PROFILE:-}${AWS_ROLE_ARN:-}${AWS_WEB_IDENTITY_TOKEN_FILE:-}${ACTIONS_ID_TOKEN_REQUEST_TOKEN:-}${ACTIONS_ID_TOKEN_REQUEST_URL:-}" ] \
  || printf '%s\n' "$*" >> "$FAKE_DIR/pnpm-with-credentials"
case "$*" in
  "--dir frontend exec playwright test --list --pass-with-no-tests --reporter=json")
    if [ "$FAKE_TAGGED" = broken ]; then
      echo '{"config": {}, "suites": [], "errors": [{"message": "SyntaxError: booking.spec.ts: Unexpected token (12:3)"}]}'
      exit 1
    fi
    jq -n --argjson count "$FAKE_TAGGED" \
      '{config: {}, suites: [{title: "booking.spec.ts", specs: [range($count) | {title: "a scenario \(.)", tags: ["@deployed"]}]}], errors: []}'
    ;;
  "--dir frontend exec playwright install --no-shell chromium")
    ;;
  "--dir frontend exec playwright test --output "*)
    # A scenario: what it was given, the mails that it expects, and what a
    # failure leaves behind.
    out=${!#}
    mkdir -p "$out/booking-chromium"
    printf '%s\n' "$SMOKE_USER" > "$FAKE_DIR/user"
    printf '%s\n' "$SMOKE_PASSWORD_FILE" > "$FAKE_DIR/password-file"
    ls -ld "$(dirname "$SMOKE_PASSWORD_FILE")" | cut -c1-10 > "$FAKE_DIR/password-directory"
    cat "$SMOKE_PASSWORD_FILE" > "$FAKE_DIR/read-password"
    printf '%s\n' "$WEB_URL" > "$FAKE_DIR/site"
    cat "$FAKE_RECORDS" >> "$SMOKE_RECORDS"
    if [ "${FAKE_LEAK:-}" = yes ]; then
      { echo "- textbox \"Password\": "; cat "$SMOKE_PASSWORD_FILE"; } > "$out/booking-chromium/error-context.md"
    fi
    if [ "${FAKE_SCENARIO:-}" = fail ]; then
      printf '%s\n' '# Error details' '' '```yaml' '- heading "Signing in failed" [level=1]' '```' \
        > "$out/booking-chromium/error-context.md"
      echo "  1) [deployed] › booking.spec.ts:31:1 › a scenario › reschedule"
      exit 1
    fi
    ;;
  "install --frozen-lockfile")
    ;;
  *)
    echo "pnpm: not a call of this test: $*" >&2
    exit 2
    ;;
esac
PNPM
cat > "$tmp/bin/curl" << 'CURL'
#!/usr/bin/env bash
printf 'curl %s\n' "$*" >> "$FAKE_CALLS"
printf '%s' "${FAKE_HEALTH:-200}"
CURL
cat > "$tmp/bin/sleep" << 'SLEEP'
#!/usr/bin/env bash
printf 'sleep %s\n' "$*" >> "$FAKE_CALLS"
SLEEP
for tool in terraform terragrunt; do
  printf '%s\n' '#!/usr/bin/env bash' "printf '$tool %s\\n' \"\$*\" >> \"\$FAKE_CALLS\"" 'exit 1' > "$tmp/bin/$tool"
done
chmod +x "$tmp/bin/aws" "$tmp/bin/pnpm" "$tmp/bin/curl" "$tmp/bin/sleep" "$tmp/bin/terraform" "$tmp/bin/terragrunt"

# smoke_user <seconds>: the user of a run at that time, as ListUsers gives it.
smoke_user() {
  jq -nc --arg email "success+smoke-$1-0a1b2c3d@simulator.amazonses.com" --arg name "user-$1" '{
    Username: $name, Enabled: true, UserStatus: "CONFIRMED",
    UserCreateDate: "2026-12-21T12:00:00.123000+09:00", UserLastModifiedDate: "2026-12-21T12:00:00.123000+09:00",
    Attributes: [{Name: "sub", Value: $name}, {Name: "email_verified", Value: "true"}, {Name: "email", Value: $email}]}'
}

now=$(date +%s)
# A user that a run which died two hours ago left, one of a run that may be
# under way, and a person whose address only begins in the same way.
jq -s '{Users: .}' > "$tmp/users.json" << USERS
$(smoke_user $((now - 7200)))
$(smoke_user $((now - 60)))
$(jq -nc '{Username: "person", Enabled: true, UserStatus: "CONFIRMED",
  Attributes: [{Name: "email", Value: "success+smoke-1@example.com"}]}')
USERS

printf '%s\n' "$(jq -nc --arg about "$reservation" \
  '{context: "notification", about: $about, mails: ["Reservation confirmed", "Reservation rescheduled", "Reservation cancelled"]}')" \
  > "$tmp/records-in"

cases=0
failures=0

# run <status variable> <command>...: the command with the stand-ins, its
# output in $tmp/out.
run() {
  : > "$tmp/calls"
  rm -f "$tmp/polls" "$tmp/user" "$tmp/password-file" "$tmp/read-password" "$tmp/set-password" \
    "$tmp/aws-without-credentials" "$tmp/pnpm-with-credentials"
  # The credentials of a job of GitHub Actions, in the variables that the
  # sign-in to AWS sets, and what the runner gives a job to ask a token with.
  PATH="$tmp/bin:$PATH" FAKE_CALLS="$tmp/calls" FAKE_DIR="$tmp" FAKE_USERS="$tmp/users.json" \
    FAKE_RECORDS="$tmp/records-in" FAKE_TAGGED="${FAKE_TAGGED:-1}" FAKE_EVENTS="$tmp/events.json" \
    GITHUB_ACTIONS="${GITHUB_ACTIONS:-}" FAKE_CREDENTIALS=an-idits-keya-token \
    AWS_ACCESS_KEY_ID=an-id AWS_SECRET_ACCESS_KEY=its-key AWS_SESSION_TOKEN=a-token \
    ACTIONS_ID_TOKEN_REQUEST_TOKEN=a-bearer ACTIONS_ID_TOKEN_REQUEST_URL=https://example.invalid/token \
    "$@" > "$tmp/out" 2>&1
}

# check <case> <condition>...: one case, which fails when the condition does.
check() {
  local name="$1"
  shift
  cases=$((cases + 1))
  if ! "$@"; then
    printf 'FAIL %s\n--- output\n%s\n--- calls\n%s\n' "$name" "$(cat "$tmp/out")" "$(cat "$tmp/calls")"
    failures=$((failures + 1))
  fi
}

says() { grep -qF -- "$1" "$tmp/out"; }
called() { grep -qF -- "$1" "$tmp/calls"; }
not() { ! "$@"; }
status_is() { [ "$status" -eq "$1" ]; }
gone() { [ ! -e "$(cat "$tmp/password-file")" ]; }
# The password of the run, read by the scenario, set by the AWS CLI, and in
# no argument of a command.
kept_secret() {
  [ -s "$tmp/read-password" ] && [ "$(cat "$tmp/read-password")" = "$(cat "$tmp/set-password")" ] \
    && ! grep -qF -f "$tmp/read-password" "$tmp/calls"
}
deleted_user() { called "cognito-idp admin-delete-user --user-pool-id $pool --username $(cat "$tmp/user")"; }

scenario() {
  status=0
  run "$script" scenario "$1" "$site" "$pool" "$tmp/records" "$tmp/results" || status=$?
}

# prd is refused before anything happens, by the script and by infra.sh.
scenario prd
check refuse-prd status_is 1
check refuse-prd-says says "it never runs against prd"
check refuse-prd-calls-nothing not test -s "$tmp/calls"
status=0
run "$root/tools/scripts/infra.sh" smoke prd || status=$?
check infra-refuses-prd status_is 1
check infra-refuses-prd-says says "it never runs against prd"
check infra-refuses-prd-calls-nothing not test -s "$tmp/calls"

# A run that passes: the users that runs which died left go, the user of
# the run is created with a password that it alone knows, of every group,
# runs the scenario, and goes; the records hold the mails.
scenario stg
check pass status_is 0
check pass-deletes-the-leftover called "cognito-idp admin-delete-user --user-pool-id $pool --username user-$((now - 7200))"
check pass-keeps-a-young-user not called "--username user-$((now - 60))"
check pass-keeps-a-person not called "--username person"
check pass-user-address grep -qE "^success\+smoke-[0-9]+-[0-9a-f]{8}@simulator\.amazonses\.com$" "$tmp/user"
check pass-creates-without-mail called "cognito-idp admin-create-user --user-pool-id $pool --username $(cat "$tmp/user") --user-attributes Name=email,Value=$(cat "$tmp/user") Name=email_verified,Value=true --message-action SUPPRESS"
check pass-permanent-password called "{\"UserPoolId\":\"$pool\",\"Username\":\"$(cat "$tmp/user")\",\"Permanent\":true}"
check pass-password-kept-secret kept_secret
check pass-password-policy grep -qE '^[A-Za-z0-9]{20,}-Aa1$' "$tmp/read-password"
check pass-password-directory-private grep -qx 'drwx------' "$tmp/password-directory"
check pass-password-gone gone
check pass-of-every-group called "cognito-idp admin-add-user-to-group --user-pool-id $pool --username $(cat "$tmp/user") --group-name staff"
check pass-deletes-the-user deleted_user
check pass-against-the-site grep -qx "$site" "$tmp/site"
check pass-asks-the-site called "curl -s -o /dev/null -w %{http_code} --max-time 20 $site/healthz"
check pass-records cmp -s "$tmp/records" "$tmp/records-in"
check pass-masks-nothing-outside-github not says "::add-mask::"
# The browser, Playwright, and pnpm got no credentials of AWS and nothing to
# ask a token with; the AWS CLI got the credentials at every call.
check pass-ran-the-scenario called "pnpm --dir frontend exec playwright test --output"
check pass-browser-without-credentials not test -e "$tmp/pnpm-with-credentials"
check pass-cli-with-credentials not test -e "$tmp/aws-without-credentials"

# In GitHub Actions the runner masks the password in the log.
GITHUB_ACTIONS=true scenario stg
check github-masks status_is 0
check github-masks-the-password grep -qxF "::add-mask::$(cat "$tmp/read-password")" "$tmp/out"

# A scenario that fails: the user goes all the same, the page that the
# scenario saw is printed, and the run names the guide.
FAKE_SCENARIO=fail scenario stg
check fail status_is 1
check fail-deletes-the-user deleted_user
check fail-password-gone gone
check fail-shows-the-page says '- heading "Signing in failed" [level=1]'
check fail-names-the-step says "› reschedule"
check fail-names-the-guide says "What to do: docs/guides/deploy.md#the-smoke-test"

# The password cannot be set: the user that was created goes.
FAKE_SET_PASSWORD=fail scenario stg
check set-password-fails not status_is 0
check set-password-fails-deletes-the-user called "cognito-idp admin-delete-user --user-pool-id $pool --username success+smoke-"
check set-password-fails-runs-no-scenario not called "playwright test --output"

# A file of Playwright that holds the password is deleted, and fails the run.
FAKE_LEAK=yes scenario stg
check leak status_is 1
check leak-deleted not test -e "$tmp/results/booking-chromium/error-context.md"
check leak-says says "booking-chromium/error-context.md. Find what put it there"
check leak-deletes-the-user deleted_user

# No scenario is tagged @deployed, as after `make init`: nothing to run, no
# user, and the site is not asked.
FAKE_TAGGED=0 scenario stg
check none status_is 0
check none-says says "no scenario of frontend/e2e/ is tagged @deployed"
check none-calls-no-aws not grep -q "^cognito-idp" "$tmp/calls"
check none-asks-no-site not called "curl"

# A file of scenarios that does not load fails the run with the error of
# Playwright, and creates no user.
FAKE_TAGGED=broken scenario stg
check broken status_is 1
check broken-says says "SyntaxError: booking.spec.ts: Unexpected token (12:3)"
check broken-calls-no-aws not grep -q "^cognito-idp" "$tmp/calls"

# A site that does not answer, as stg outside its working hours: no user,
# and the way to start it.
FAKE_HEALTH=503 scenario stg
check down status_is 1
check down-says says "answers 503, not 200"
check down-starts says "make infra-start ENV=stg"
check down-calls-no-aws not grep -q "^cognito-idp" "$tmp/calls"

# line <reservation> <fact> <outcome> [<use case>]: an event of
# FilterLogEvents whose message is the line of a use case of Notification.
line() {
  jq -nc --arg about "$1" --arg fact "$2" --arg outcome "$3" --arg case "${4:-NotifyConfirmation}" '{
    logStreamName: "notification/notification-worker/5b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e",
    timestamp: 1797822061000, ingestionTime: 1797822063000, eventId: "38123456789012345678901234567890123456789012345678901234",
    message: ({time: "2026-12-21T03:01:01.123456Z", level: "INFO", msg: "use case", service: "notification-worker",
      trace_id: "4bf92f3577b34da6a3ce929d0e0e4736", span_id: "5c6d7e8f90a1b2c3",
      use_case: $case, actor_kind: "process", actor_id: "notification",
      aggregate_id: $about, event_id: "e-\($fact)", event_type: "reservation.ReservationConfirmed.v1",
      fact_id: $fact, outcome: $outcome} | tojson)}'
}

# events <file> <event>...: an answer of FilterLogEvents.
events() {
  local file="$1"
  shift
  printf '%s\n' "$@" | jq -s '{events: ., searchedLogStreams: []}' > "$file"
}

wait_case() {
  status=0
  run "$script" wait notification "$group" 1797822000 "$1" "$tmp/records-in" || status=$?
}

# Three facts of the reservation, one of them handled twice: three mails.
events "$tmp/events.json" "$(line "$reservation" f1 succeeded)" "$(line "$reservation" f2 succeeded NotifyRescheduling)" \
  "$(line "$reservation" f2 succeeded NotifyRescheduling)" "$(line "$reservation" f3 succeeded NotifyCancellation)" \
  '{"logStreamName": "notification/x", "timestamp": 1, "message": "not a line of JSON"}'
wait_case 180
check sent status_is 0
check sent-says says "notification sent the 3 mails about $reservation: Reservation confirmed, Reservation rescheduled, Reservation cancelled"
check sent-asks-the-reservation called "logs filter-log-events --log-group-name $group --start-time 1797822000000 --filter-pattern { \$.msg = \"use case\" && \$.aggregate_id = \"$reservation\" } --output json"
check sent-waits-not not called "sleep"

# A mail of another reservation is not a mail of this one, and a fact whose
# use case failed sent no mail.
events "$tmp/events.json" "$(line "$reservation" f1 succeeded)" "$(line "$reservation" f2 succeeded NotifyRescheduling)" \
  "$(line "$other" f9 succeeded NotifyCancellation)" "$(line "$reservation" f3 failed NotifyCancellation)"
wait_case 0
check other status_is 1
check other-says says "the log group $group names the sending of 2 of the 3 mails about $reservation (Reservation confirmed, Reservation rescheduled, Reservation cancelled); lines that did not succeed: NotifyCancellation failed (event e-f3)"
check other-names-the-guide says "What to do: docs/guides/deploy.md#the-smoke-test"

# The last mail comes at the second poll.
events "$tmp/events.json.1" "$(line "$reservation" f1 succeeded)" "$(line "$reservation" f2 succeeded NotifyRescheduling)"
events "$tmp/events.json" "$(line "$reservation" f1 succeeded)" "$(line "$reservation" f2 succeeded NotifyRescheduling)" \
  "$(line "$reservation" f3 succeeded NotifyCancellation)"
wait_case 180
check later status_is 0
check later-waits says "waiting for the mails of notification, 180 seconds at most"
check later-sleeps called "sleep 10"
rm -f "$tmp/events.json.1"

# The job of the smoke test: `infra.sh smoke` with the inputs that the job of
# the deployment handed over runs the scenario and the wait, and reads no
# state: neither Terraform nor Terragrunt is called, which the role of the
# job could not serve.
infra_smoke() {
  status=0
  run "$root/tools/scripts/infra.sh" smoke stg || status=$?
}
export SMOKE_SITE="$site" SMOKE_USER_POOL="$pool" SMOKE_LOG_GROUPS="{\"notification\":\"$group\",\"reservation\":\"/stg/reservation\"}"
infra_smoke
check handed-over status_is 0
check handed-over-runs-the-scenario called "pnpm --dir frontend exec playwright test --output"
check handed-over-against-the-site grep -qx "$site" "$tmp/site"
check handed-over-in-the-pool called "cognito-idp admin-create-user --user-pool-id $pool"
check handed-over-reads-the-group-of-the-context called "logs filter-log-events --log-group-name $group "
check handed-over-reads-no-state not called "terragrunt "
check handed-over-needs-no-terraform not called "terraform "
check handed-over-browser-without-credentials not test -e "$tmp/pnpm-with-credentials"

# A scenario that expects a mail of a context whose log group was not handed
# over fails, and says which.
SMOKE_LOG_GROUPS='{"reservation":"/stg/reservation"}' infra_smoke
check no-group-of-the-context status_is 1
check no-group-of-the-context-says says "expects a mail of the context notification"
check no-group-of-the-context-reads-no-state not called "terragrunt "

# The inputs come together: with one of them lost, the job fails before it
# makes anything, and does not turn to the state.
SMOKE_USER_POOL='' infra_smoke
check input-lost status_is 2
check input-lost-says says "come together"
check input-lost-calls-nothing not test -s "$tmp/calls"
SMOKE_LOG_GROUPS='/stg/notification' infra_smoke
check groups-not-an-object status_is 2
check groups-not-an-object-calls-nothing not test -s "$tmp/calls"
unset SMOKE_SITE SMOKE_USER_POOL SMOKE_LOG_GROUPS

# The inputs of prd are not printed either.
status=0
run "$root/tools/scripts/infra.sh" smoke-inputs prd || status=$?
check inputs-refuse-prd status_is 1
check inputs-refuse-prd-says says "it never runs against prd"
check inputs-refuse-prd-calls-nothing not test -s "$tmp/calls"

# A context without records waits for nothing.
status=0
run "$script" wait facility /stg/facility 1797822000 180 "$tmp/records-in" || status=$?
check no-records status_is 0
check no-records-calls-nothing not test -s "$tmp/calls"

# What is not an id never reaches a filter pattern.
printf '%s\n' '{"context": "notification", "about": "x\" || $.msg = \"y", "mails": ["Reservation confirmed"]}' > "$tmp/bad-records"
status=0
run "$script" wait notification "$group" 1797822000 180 "$tmp/bad-records" || status=$?
check not-an-id status_is 1
check not-an-id-calls-nothing not test -s "$tmp/calls"

# Neither scenario nor wait.
status=0
run "$script" check stg || status=$?
check usage status_is 2

if [ "$failures" -ne 0 ]; then
  exit 1
fi
echo "smoke_deployed_test: $cases cases passed"
