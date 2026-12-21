#!/usr/bin/env bash
# Tests for tools/scripts/infra-hours.sh: what `make infra-start` and
# `make infra-stop` do to the services of a cluster outside its working hours
# (TPL-0034), the refusal of `infra.sh start|stop` for an environment without
# working hours, and the rule rehearse/hours of the rehearsal.
#
# The scheduled actions are those of DescribeScheduledActions, in the fields
# that the API Reference of Application Auto Scaling gives for the object
# ScheduledAction, as the modules web and context-service create them for
# the services of stg. Nothing here reaches AWS or the emulator: a stand-in
# for the AWS CLI, first in the PATH, answers the four calls of the script
# and writes each call to a file.
#
# Usage: tools/tests/infra_hours_test.sh   (`make test-infra-hours` runs it)
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/infra-hours-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

account=111111111111
region=ap-northeast-1
cluster="arn:aws:ecs:$region:$account:cluster/stg"

mkdir "$tmp/bin"
cat > "$tmp/bin/aws" << 'AWS'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$FAKE_AWS_CALLS"
case "${1:-} ${2:-}" in
  "ecs list-services")
    jq -R --arg prefix "arn:aws:ecs:ap-northeast-1:111111111111:service/stg/" '$prefix + .' "$FAKE_SERVICES" \
      | jq -s '{serviceArns: .}'
    ;;
  "application-autoscaling describe-scheduled-actions")
    jq -s '{ScheduledActions: .}' "$FAKE_ACTIONS"
    ;;
  "application-autoscaling register-scalable-target")
    echo '{"ScalableTargetARN": "arn:aws:application-autoscaling:ap-northeast-1:111111111111:scalable-target/0ec5"}'
    ;;
  "ecs update-service")
    echo '{"service": {}}'
    ;;
  *)
    echo "aws: not a call of this test: $*" >&2
    exit 2
    ;;
esac
AWS
chmod +x "$tmp/bin/aws"

# action <cluster> <service> start|stop <capacity>: a scheduled action as
# the modules create it.
action() {
  local schedule
  if [ "$3" = start ]; then
    schedule="cron(0 8 ? * MON,TUE,WED,THU,FRI *)"
  else
    schedule="cron(0 20 * * ? *)"
  fi
  jq -nc --arg account "$account" --arg region "$region" --arg cluster "$1" --arg service "$2" \
    --arg action "$3" --argjson capacity "$4" --arg schedule "$schedule" '{
      ScheduledActionName: "\($service)-\($action)",
      ScheduledActionARN: "arn:aws:autoscaling:\($region):\($account):scheduledAction:4a1d:resource/ecs/service/\($cluster)/\($service):scheduledActionName/\($service)-\($action)",
      ServiceNamespace: "ecs", Schedule: $schedule, Timezone: "Asia/Tokyo",
      ResourceId: "service/\($cluster)/\($service)", ScalableDimension: "ecs:service:DesiredCount",
      ScalableTargetAction: {MinCapacity: $capacity, MaxCapacity: $capacity},
      CreationTime: "2026-12-21T03:01:12.417000+00:00"}'
}

# The services of stg with the samples, each with its two actions; the
# worker of Notification runs two tasks.
services="web
facility
reservation
reservation-relay
notification-worker"
actions=""
for service in $services; do
  count=1
  [ "$service" != notification-worker ] || count=2
  actions="$actions$(action stg "$service" start "$count")
$(action stg "$service" stop 0)
"
done

cases=0
failures=0
# expect <case> <services> <actions> <expected status> <expected output> <command>...
expect() {
  local name="$1" got status
  cases=$((cases + 1))
  printf '%s' "$2" > "$tmp/services"
  printf '%s' "$3" > "$tmp/actions"
  : > "$tmp/calls"
  got=$(PATH="$tmp/bin:$PATH" FAKE_SERVICES="$tmp/services" FAKE_ACTIONS="$tmp/actions" FAKE_AWS_CALLS="$tmp/calls" \
    "${@:6}" 2>&1)
  status=$?
  if [ "$got" != "$5" ] || [ "$status" -ne "$4" ]; then
    printf 'FAIL %s (status %s, want %s)\n--- got\n%s\n--- want\n%s\n' "$name" "$status" "$4" "$got" "$5"
    failures=$((failures + 1))
  fi
}

# calls <case> <expected calls that change something, a line each>
calls() {
  local got
  cases=$((cases + 1))
  got=$(grep -E '^(application-autoscaling register-scalable-target|ecs update-service) ' "$tmp/calls")
  if [ "$got" != "$2" ]; then
    printf 'FAIL %s\n--- got\n%s\n--- want\n%s\n' "$1" "$got" "$2"
    failures=$((failures + 1))
  fi
}

# changes <start|stop> <service> <count>: the two calls for one service.
changes() {
  printf 'application-autoscaling register-scalable-target --service-namespace ecs --scalable-dimension ecs:service:DesiredCount --resource-id service/stg/%s --min-capacity %s --max-capacity %s --output json\n' "$2" "$3" "$3"
  printf 'ecs update-service --cluster %s --service %s --desired-count %s --output json\n' "$cluster" "$2" "$3"
}

# Start: each service goes to the count of its action <service>-start, the
# range of its target first, and then its desired count, in the order of
# the names.
expect start "$services" "$actions" 0 "infra: facility of stg: desired count 1, until its next scheduled action
infra: notification-worker of stg: desired count 2, until its next scheduled action
infra: reservation of stg: desired count 1, until its next scheduled action
infra: reservation-relay of stg: desired count 1, until its next scheduled action
infra: web of stg: desired count 1, until its next scheduled action" \
  "$root/tools/scripts/infra-hours.sh" start "$cluster"
calls start-calls "$(changes start facility 1)
$(changes start notification-worker 2)
$(changes start reservation 1)
$(changes start reservation-relay 1)
$(changes start web 1)"

# Stop: each service goes to the count of its action <service>-stop, 0.
expect stop "$services" "$actions" 0 "infra: facility of stg: desired count 0, until its next scheduled action
infra: notification-worker of stg: desired count 0, until its next scheduled action
infra: reservation of stg: desired count 0, until its next scheduled action
infra: reservation-relay of stg: desired count 0, until its next scheduled action
infra: web of stg: desired count 0, until its next scheduled action" \
  "$root/tools/scripts/infra-hours.sh" stop "$cluster"
calls stop-calls "$(changes stop facility 0)
$(changes stop notification-worker 0)
$(changes stop reservation 0)
$(changes stop reservation-relay 0)
$(changes stop web 0)"

# A service without its action has no count to go to: the script names it
# and changes no service at all. The action of a service of the same name in
# another cluster is not its action, nor is an action of another name.
expect missing "$services
billing" "$actions$(action prd billing start 3)
$(action stg billing stop 0)" 1 "infra: these services of stg have no scheduled action <service>-start, so nothing says how many tasks they run: billing. The modules web and context-service give one to every service of an environment with working hours: deploy the environment (TPL-0034)" \
  "$root/tools/scripts/infra-hours.sh" start "$cluster"
calls missing-changes-nothing ""

# An environment whose services have no action at all, as one without
# working hours: every service is named.
expect none "$services" "" 1 "infra: these services of stg have no scheduled action <service>-stop, so nothing says how many tasks they run: facility notification-worker reservation reservation-relay web. The modules web and context-service give one to every service of an environment with working hours: deploy the environment (TPL-0034)" \
  "$root/tools/scripts/infra-hours.sh" stop "$cluster"
calls none-changes-nothing ""

# A cluster without services has nothing to start.
expect empty "" "$actions" 0 "infra: the cluster stg has no service to start" \
  "$root/tools/scripts/infra-hours.sh" start "$cluster"
calls empty-changes-nothing ""

# Neither start nor stop.
expect usage "$services" "$actions" 2 "usage: infra-hours.sh start|stop <cluster> | verify <directory of the environment> <services> <actions>" \
  "$root/tools/scripts/infra-hours.sh" restart "$cluster"

# The rule rehearse/hours, on the facts that verify_hours of
# tools/scripts/infra.sh reads from the emulator: an environment with
# working hours and one without, each with its env.hcl.
mkdir -p "$tmp/live/stg" "$tmp/live/prd"
printf '%s\n' 'locals {' '  desired_count = 1' '  working_hours = {' '    days = ["MON"]' '  }' '}' > "$tmp/live/stg/env.hcl"
printf '%s\n' 'locals {' '  desired_count = 1' '' '  working_hours = null' '}' > "$tmp/live/prd/env.hcl"
place="$tmp/live/stg/env.hcl:3"

# verify <case> <environment> <services> <actions> <expected status> <expected output>
verify() {
  local name="$1" got status
  cases=$((cases + 1))
  printf '%s' "$3" > "$tmp/services"
  printf '%s' "$4" | jq -s '{ScheduledActions: .}' > "$tmp/actions.json"
  got=$("$root/tools/scripts/infra-hours.sh" verify "$tmp/live/$2" "$tmp/services" "$tmp/actions.json" 2>&1)
  status=$?
  if [ "$got" != "$6" ] || [ "$status" -ne "$5" ]; then
    printf 'FAIL %s (status %s, want %s)\n--- got\n%s\n--- want\n%s\n' "$name" "$status" "$5" "$got" "$6"
    failures=$((failures + 1))
  fi
}

# Every service of stg has both actions.
verify verify-hours stg "$services" "$actions" 0 ""

# A service without its action to stop would run all night, and one without
# its action to start would not come back; the action of a service of the
# same name in another cluster does not count.
verify verify-missing stg "$services
billing
search" "$actions$(action stg billing start 1)
$(action prd billing stop 0)
$(action stg search stop 0)" 1 "$place: [rehearse/hours] the service search of stg has no scheduled action search-start: it would not run its tasks again at the start of the working hours (TPL-0034). The modules web and context-service give it to every service that they create
$place: [rehearse/hours] the service billing of stg has no scheduled action billing-stop: it would run its tasks outside the working hours (TPL-0034). The modules web and context-service give it to every service that they create"

# Without services, the rule would prove nothing.
verify verify-empty stg "" "" 1 "$place: [rehearse/hours] the cluster stg has no service: the rule would prove nothing"

# prd names no working hours: a service of prd with an action would stop.
verify verify-without-hours prd "web
facility" "$(action prd web stop 0)
$(action stg facility stop 0)" 1 "$tmp/live/prd/env.hcl:4: [rehearse/hours] the service web of prd has the scheduled action web-stop, but env.hcl names no working hours, so the service must run all the time (TPL-0034)"
verify verify-without-hours-none prd "web
facility" "" 0 ""

# prd names no working hours (infra/live/prd/env.hcl): `infra.sh start` and
# `infra.sh stop` refuse it before they reach AWS.
expect refuse-start "$services" "$actions" 1 "infra: prd names no working hours in env.hcl: its services run all the time, and no schedule says how many tasks to start (TPL-0034)" \
  "$root/tools/scripts/infra.sh" start prd
cases=$((cases + 1))
if [ -s "$tmp/calls" ]; then
  printf 'FAIL refuse-start-reaches-no-aws\n%s\n' "$(cat "$tmp/calls")"
  failures=$((failures + 1))
fi
expect refuse-stop "$services" "$actions" 1 "infra: prd names no working hours in env.hcl: its services run all the time, and no schedule says how many tasks to stop (TPL-0034)" \
  "$root/tools/scripts/infra.sh" stop prd

if [ "$failures" -gt 0 ]; then
  echo "infra_hours_test: $failures of $cases cases failed"
  exit 1
fi
echo "infra_hours_test: $cases cases passed"
