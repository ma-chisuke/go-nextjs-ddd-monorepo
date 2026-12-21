#!/usr/bin/env bash
# Tests for tools/scripts/infra-steady.sh: the verdict on each service of a
# cluster after the apply of a deployment, steady, failed, or in progress,
# and the lines that a person reads for a service that is not steady.
#
# The services are those of DescribeServices and their service deployments
# those of ListServiceDeployments, in the fields and the values that the API
# Reference of Amazon ECS gives for the objects Service, Deployment, and
# ServiceDeploymentBrief, as the AWS CLI prints them: times in ISO 8601 with
# a fraction and an offset. The reasons and the events are the texts of
# the developer guide, or those that AWS Emulator gives where the guide shows
# none. Nothing here reaches AWS or the emulator.
#
# Usage: tools/tests/infra_steady_test.sh   (`make test-infra-steady` runs it)
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/infra-steady-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

account=arn:aws:ecs:ap-northeast-1:111111111111
# The time before the apply: 2026-12-21T03:00:00Z.
since=1797822000
breaker='ECS deployment circuit breaker: tasks failed to start.'

# deployment <status> <task definition> <rollout state> <running> <desired> [<failed tasks>]
deployment() {
  jq -nc --arg account "$account" --arg status "$1" --arg definition "$2" --arg rollout "$3" \
    --argjson running "$4" --argjson desired "$5" --argjson failed "${6:-0}" --arg breaker "$breaker" '{
      id: "ecs-svc/4980306466373577095", status: $status,
      taskDefinition: "\($account):task-definition/\($definition)",
      desiredCount: $desired, pendingCount: 0, runningCount: $running, failedTasks: $failed,
      createdAt: "2026-12-21T03:01:12.417000+00:00", updatedAt: "2026-12-21T03:04:40.112000+00:00",
      launchType: "FARGATE", rolloutState: $rollout,
      rolloutStateReason: (if $rollout == "FAILED" then $breaker
        elif $rollout == "COMPLETED" then "ECS deployment ecs-svc/4980306466373577095 completed."
        else "ECS deployment ecs-svc/4980306466373577095 in progress." end)}'
}

# brief <status> <created at> [<status reason>]
brief() {
  jq -nc --arg account "$account" --arg status "$1" --arg created "$2" --arg reason "${3:-}" '{
      serviceDeploymentArn: "\($account):service-deployment/stg/web/NCWGC2ZR-taawPAYrIaU5",
      serviceArn: "\($account):service/stg/web", clusterArn: "\($account):cluster/stg",
      createdAt: $created, startedAt: $created,
      targetServiceRevisionArn: "\($account):service-revision/stg/web/4980306466373577095",
      status: $status} + (if $reason == "" then {} else {statusReason: $reason} end)'
}

# service <name> <desired> <running> <deployments, a line each> <briefs, a line each> [<status>]
service() {
  jq -nc --arg account "$account" --arg name "$1" --argjson desired "$2" --argjson running "$3" \
    --argjson deployments "$(printf '%s\n' "$4" | jq -cs .)" --argjson briefs "$(printf '%s\n' "$5" | jq -cs .)" \
    --arg status "${6:-ACTIVE}" '{
      serviceArn: "\($account):service/stg/\($name)", serviceName: $name, clusterArn: "\($account):cluster/stg",
      status: $status, desiredCount: $desired, runningCount: $running, pendingCount: 0,
      launchType: "FARGATE", taskDefinition: ($deployments[0].taskDefinition // null),
      deployments: $deployments, events: [], serviceDeployments: $briefs}'
}

# services <service, a line each>: the input of the script.
services() {
  printf '%s\n' "$1" | jq -cs --argjson since "$since" '{since: $since, services: .}'
}

cases=0
failures=0
# expect <case> <services> <expected verdict, with | for each tab> [<mode>]
expect() {
  local name="$1" got status
  cases=$((cases + 1))
  printf '%s\n' "$2" > "$tmp/services.json"
  got=$("$root/tools/scripts/infra-steady.sh" "${4:-verdict}" < "$tmp/services.json" 2>&1)
  status=$?
  got=$(printf '%s' "$got" | tr '\t' '|')
  if [ "$got" != "$3" ] || [ "$status" -ne 0 ]; then
    printf 'FAIL %s (status %s)\n--- got\n%s\n--- want\n%s\n' "$name" "$status" "$got" "$3"
    failures=$((failures + 1))
  fi
}

ok=SUCCESSFUL

# A new deployment that completed: its service deployment is SUCCESSFUL, and
# the service runs the new task definition alone.
expect completed "$(services "$(service facility 1 1 \
  "$(deployment PRIMARY stg-facility:8 COMPLETED 1 1)" \
  "$(brief $ok 2026-12-21T03:01:12.417000+00:00)")")" \
  "steady|facility|PRIMARY stg-facility:8 COMPLETED, 1 of 1 running|its deployment is SUCCESSFUL"

# A deployment in progress: the new tasks start beside the old ones, so the
# service has two deployments, and runs as many tasks as it wants, the old
# ones.
expect in-progress "$(services "$(service reservation 1 1 \
  "$(deployment PRIMARY stg-reservation:8 IN_PROGRESS 0 1)
$(deployment ACTIVE stg-reservation:7 COMPLETED 1 1)" \
  "$(brief IN_PROGRESS 2026-12-21T03:01:12.417000+00:00)")")" \
  "in-progress|reservation|PRIMARY stg-reservation:8 IN_PROGRESS, 0 of 1 running; ACTIVE stg-reservation:7 COMPLETED, 1 of 1 running|its deployment is IN_PROGRESS"

# A deployment that ListServiceDeployments does not list yet is in progress
# as long as DescribeServices says so.
expect in-progress-unlisted "$(services "$(service reservation 1 1 \
  "$(deployment PRIMARY stg-reservation:8 IN_PROGRESS 1 1)" "")")" \
  "in-progress|reservation|PRIMARY stg-reservation:8 IN_PROGRESS, 1 of 1 running|the PRIMARY deployment is IN_PROGRESS"

# A deployment that failed and was rolled back: the service runs the old task
# definition with one COMPLETED deployment, as a steady service does. The
# rollback started a service deployment of its own, which succeeded, and an
# earlier one of the day before is older than the apply.
rolled='Service deployment rolled back because the circuit breaker threshold was exceeded.'
expect rolled-back "$(services "$(service web 1 1 \
  "$(deployment PRIMARY stg-web:6 COMPLETED 1 1)" \
  "$(brief $ok 2026-12-21T03:09:31.004000+00:00)
$(brief ROLLBACK_SUCCESSFUL 2026-12-21T03:01:12.417000+00:00 "$rolled")
$(brief $ok 2026-12-20T03:01:40.000000+00:00)")")" \
  "failed|web|PRIMARY stg-web:6 COMPLETED, 1 of 1 running|its deployment ended ROLLBACK_SUCCESSFUL: $rolled"

# Any service deployment since the apply began that was rolled back fails
# the service, also after one that succeeded.
expect rolled-back-later "$(services "$(service web 1 1 \
  "$(deployment PRIMARY stg-web:7 COMPLETED 1 1)" \
  "$(brief $ok 2026-12-21T03:00:30.000000+00:00)
$(brief ROLLBACK_SUCCESSFUL 2026-12-21T03:01:12.417000+00:00 "$rolled")")")" \
  "failed|web|PRIMARY stg-web:7 COMPLETED, 1 of 1 running|its deployment ended ROLLBACK_SUCCESSFUL: $rolled"

# While the rollback runs: the old deployment is PRIMARY again, and the one
# that failed is ACTIVE until its tasks are gone.
expect rolling-back "$(services "$(service web 1 1 \
  "$(deployment PRIMARY stg-web:6 IN_PROGRESS 1 1)
$(deployment ACTIVE stg-web:7 FAILED 0 1 3)" \
  "$(brief ROLLBACK_IN_PROGRESS 2026-12-21T03:01:12.417000+00:00)")")" \
  "failed|web|PRIMARY stg-web:6 IN_PROGRESS, 1 of 1 running; ACTIVE stg-web:7 FAILED, 0 of 1 running, 3 failed|its deployment ended ROLLBACK_IN_PROGRESS: no reason given"

# A deployment that failed without a rollback: the first deployment of a new
# service has nothing to go back to, and stays FAILED.
nothing="This service deployment couldn't be rolled back because service $account:service/stg/notification-worker has no previous service revision."
expect no-rollback "$(services "$(service notification-worker 1 0 \
  "$(deployment PRIMARY stg-notification-worker:1 FAILED 0 1 3)" \
  "$(brief ROLLBACK_FAILED 2026-12-21T03:01:12.417000+00:00 "$nothing")")")" \
  "failed|notification-worker|PRIMARY stg-notification-worker:1 FAILED, 0 of 1 running, 3 failed|its deployment ended ROLLBACK_FAILED: $nothing"

# A FAILED deployment fails the service also without a service deployment,
# and a deployment that someone stopped fails it too.
expect failed-deployment "$(services "$(service facility 1 0 "$(deployment PRIMARY stg-facility:8 FAILED 0 1 3)" "")
$(service reservation 1 1 "$(deployment PRIMARY stg-reservation:7 COMPLETED 1 1)" \
  "$(brief STOPPED 2026-12-21T03:01:12.417000+00:00)")")" \
  "failed|facility|PRIMARY stg-facility:8 FAILED, 0 of 1 running, 3 failed|a deployment is FAILED: $breaker
failed|reservation|PRIMARY stg-reservation:7 COMPLETED, 1 of 1 running|its deployment ended STOPPED: no reason given"

# A service that wants no task, such as a relay outside working hours
# (TPL-0034): steady when it runs none, after a deployment or without one.
expect no-task "$(services "$(service reservation-relay 0 0 \
  "$(deployment PRIMARY stg-reservation-relay:8 COMPLETED 0 0)" \
  "$(brief $ok 2026-12-21T03:01:12.417000+00:00)")
$(service other-relay 0 0 "$(deployment PRIMARY stg-other-relay:3 COMPLETED 0 0)" "")")" \
  "steady|other-relay|PRIMARY stg-other-relay:3 COMPLETED, 0 of 0 running|no deployment since the apply began
steady|reservation-relay|PRIMARY stg-reservation-relay:8 COMPLETED, 0 of 0 running|its deployment is SUCCESSFUL"

# A service with two deployments is not steady, even when the service
# deployment says that it succeeded: the old tasks are still stopping.
expect two-deployments "$(services "$(service facility 1 1 \
  "$(deployment PRIMARY stg-facility:8 COMPLETED 1 1)
$(deployment ACTIVE stg-facility:7 COMPLETED 1 1)" \
  "$(brief $ok 2026-12-21T03:01:12.417000+00:00)")")" \
  "in-progress|facility|PRIMARY stg-facility:8 COMPLETED, 1 of 1 running; ACTIVE stg-facility:7 COMPLETED, 1 of 1 running|2 deployments"

# A service that the apply left alone is judged by what it runs: its
# rollback of the day before is older than the apply, and a service with a
# task fewer than it wants is in progress.
expect left-alone "$(services "$(service facility 1 1 "$(deployment PRIMARY stg-facility:7 COMPLETED 1 1)" \
  "$(brief ROLLBACK_SUCCESSFUL 2026-12-20T03:01:12.417000+00:00 "$rolled")")
$(service web 1 0 "$(deployment PRIMARY stg-web:6 COMPLETED 0 1)" "")")" \
  "steady|facility|PRIMARY stg-facility:7 COMPLETED, 1 of 1 running|no deployment since the apply began
in-progress|web|PRIMARY stg-web:6 COMPLETED, 0 of 1 running|0 of 1 tasks running"

# The times of the CLI carry the offset of the machine: 23:00:00.5 at -04:00
# is half a second after the apply started, and 11:59:59 at +09:00 a second
# before. A number is a time in seconds, as the API sends it.
expect times "$(services "$(service facility 1 1 "$(deployment PRIMARY stg-facility:7 COMPLETED 1 1)" \
  "$(brief ROLLBACK_SUCCESSFUL 2026-12-20T23:00:00.500000-04:00 "$rolled")")
$(service reservation 1 1 "$(deployment PRIMARY stg-reservation:7 COMPLETED 1 1)" \
    "$(brief ROLLBACK_SUCCESSFUL 2026-12-21T11:59:59.999000+09:00 "$rolled")")
$(service web 1 1 "$(deployment PRIMARY stg-web:7 COMPLETED 1 1)" \
    "$(brief ROLLBACK_SUCCESSFUL 2026-12-21T03:00:00Z "$rolled" | jq -c ".createdAt = $since")")")" \
  "failed|facility|PRIMARY stg-facility:7 COMPLETED, 1 of 1 running|its deployment ended ROLLBACK_SUCCESSFUL: $rolled
steady|reservation|PRIMARY stg-reservation:7 COMPLETED, 1 of 1 running|no deployment since the apply began
failed|web|PRIMARY stg-web:7 COMPLETED, 1 of 1 running|its deployment ended ROLLBACK_SUCCESSFUL: $rolled"

# A service that is being deleted is not judged, and a cluster without
# services has no verdict at all.
expect draining "$(services "$(service old 0 1 "$(deployment PRIMARY stg-old:2 IN_PROGRESS 1 0)" "" DRAINING)")" ""
expect empty "$(services "")" ""

# What a person reads: for each service that is not steady, why, its
# deployments, its five last events, and its last stopped task with the
# reason of each container that has one. A steady service says nothing. ECS
# rolled web back, so its last stopped task is the last of those of the new
# task definition: the rollback, whose service deployment targets the old
# revision, stopped an old task after them. The last stopped task of
# reservation, in progress, is the last of its deployment that is not over,
# although an old task stopped after it; the relay lists none of its
# deployment, so its last stopped task is the last of all.
events='[
  {"id": "e6", "createdAt": "2026-12-21T03:06:02.000000+00:00", "message": "(service web) (deployment ecs-svc/4980306466373577095) deployment failed: tasks failed to start."},
  {"id": "e5", "createdAt": "2026-12-21T03:05:40.000000+00:00", "message": "(service web) has started 1 tasks: (task 3b2f)."},
  {"id": "e4", "createdAt": "2026-12-21T03:04:12.000000+00:00", "message": "(service web) has started 1 tasks: (task 9c1a)."},
  {"id": "e3", "createdAt": "2026-12-21T03:02:50.000000+00:00", "message": "(service web) has started 1 tasks: (task 51d0)."},
  {"id": "e2", "createdAt": "2026-12-21T03:01:13.000000+00:00", "message": "(service web) has started 1 tasks: (task 0aa7)."},
  {"id": "e1", "createdAt": "2026-12-20T03:04:00.000000+00:00", "message": "(service web) has reached a steady state."}
]'
tasks='[
  {"taskArn": "t1", "startedBy": "ecs-svc/4980306466373577095", "stoppedAt": "2026-12-21T03:04:01.000000+00:00",
   "taskDefinitionArn": "arn:aws:ecs:ap-northeast-1:111111111111:task-definition/stg-web:7",
   "stopCode": "TaskFailedToStart", "stoppedReason": "Task failed container health checks",
   "containers": [{"name": "web", "exitCode": null, "reason": null}]},
  {"taskArn": "t2", "startedBy": "ecs-svc/4980306466373577095", "stoppedAt": "2026-12-21T12:05:30.000000+09:00",
   "taskDefinitionArn": "arn:aws:ecs:ap-northeast-1:111111111111:task-definition/stg-web:7",
   "stopCode": "EssentialContainerExited", "stoppedReason": "Essential container in task exited",
   "containers": [{"name": "web", "exitCode": 1, "reason": null}, {"name": "collector", "exitCode": null, "reason": "OutOfMemoryError: Container killed due to memory usage"}, {"name": "ecs-service-connect-x", "exitCode": null, "reason": null}]},
  {"taskArn": "t3", "startedBy": "ecs-svc/1485800978477494678", "stoppedAt": "2026-12-21T03:07:10.000000+00:00",
   "taskDefinitionArn": "arn:aws:ecs:ap-northeast-1:111111111111:task-definition/stg-web:6",
   "stopCode": "ServiceSchedulerInitiated", "stoppedReason": "Task stopped by deployment ecs-svc/1485800978477494678",
   "containers": [{"name": "web", "exitCode": 0, "reason": null}]}
]'
web=$(service web 1 1 "$(deployment PRIMARY stg-web:6 COMPLETED 1 1)" \
  "$(brief IN_PROGRESS 2026-12-21T03:06:03.000000+00:00 \
    | jq -c '.targetServiceRevisionArn |= sub("[0-9]+$"; "1485800978477494678")')
$(brief ROLLBACK_SUCCESSFUL 2026-12-21T03:01:12.417000+00:00 "$rolled")" \
  | jq -c --argjson events "$events" --argjson tasks "$tasks" '.events = $events | .stoppedTasks = $tasks')
relay=$(service reservation-relay 1 0 "$(deployment PRIMARY stg-reservation-relay:8 IN_PROGRESS 0 1)" \
  "$(brief IN_PROGRESS 2026-12-21T03:01:12.417000+00:00)" \
  | jq -c --argjson tasks "$tasks" '.stoppedTasks = [$tasks[2]]')
reservation=$(service reservation 1 0 "$(deployment PRIMARY stg-reservation:8 IN_PROGRESS 0 1)" \
  "$(brief IN_PROGRESS 2026-12-21T03:01:12.417000+00:00)" \
  | jq -c --argjson tasks "$tasks" '.stoppedTasks = [$tasks[0], $tasks[2]]')
facility=$(service facility 1 1 "$(deployment PRIMARY stg-facility:8 COMPLETED 1 1)" "$(brief $ok 2026-12-21T03:01:12.417000+00:00)")
expect report "$(services "$web
$relay
$reservation
$facility")" "infra: reservation: not steady yet: its deployment is IN_PROGRESS
infra: reservation: deployments: PRIMARY stg-reservation:8 IN_PROGRESS, 0 of 1 running
infra: reservation: last stopped task, of ecs-svc/4980306466373577095, at 2026-12-21T03:04:01.000000+00:00: TaskFailedToStart: Task failed container health checks
infra: reservation-relay: not steady yet: its deployment is IN_PROGRESS
infra: reservation-relay: deployments: PRIMARY stg-reservation-relay:8 IN_PROGRESS, 0 of 1 running
infra: reservation-relay: last stopped task, of ecs-svc/1485800978477494678, at 2026-12-21T03:07:10.000000+00:00: ServiceSchedulerInitiated: Task stopped by deployment ecs-svc/1485800978477494678
infra: reservation-relay: container web: exit code 0: no reason given
infra: web: failed: its deployment ended ROLLBACK_SUCCESSFUL: $rolled
infra: web: deployments: PRIMARY stg-web:6 COMPLETED, 1 of 1 running
infra: web: event 2026-12-21T03:06:02.000000+00:00: (service web) (deployment ecs-svc/4980306466373577095) deployment failed: tasks failed to start.
infra: web: event 2026-12-21T03:05:40.000000+00:00: (service web) has started 1 tasks: (task 3b2f).
infra: web: event 2026-12-21T03:04:12.000000+00:00: (service web) has started 1 tasks: (task 9c1a).
infra: web: event 2026-12-21T03:02:50.000000+00:00: (service web) has started 1 tasks: (task 51d0).
infra: web: event 2026-12-21T03:01:13.000000+00:00: (service web) has started 1 tasks: (task 0aa7).
infra: web: last stopped task, of ecs-svc/4980306466373577095, at 2026-12-21T12:05:30.000000+09:00: EssentialContainerExited: Essential container in task exited
infra: web: container web: exit code 1: no reason given
infra: web: container collector: exit code -: OutOfMemoryError: Container killed due to memory usage" report

# A service whose deployment is FAILED, without a rollback: its last stopped
# task is the last of those that the FAILED deployment started, also when an
# older task stopped after them.
failing=$(service web 1 0 "$(deployment PRIMARY stg-web:7 FAILED 0 1 3)" \
  "$(brief ROLLBACK_FAILED 2026-12-21T03:01:12.417000+00:00 "${nothing/notification-worker/web}")" \
  | jq -c --argjson tasks "$tasks" '.stoppedTasks = $tasks')
expect report-no-rollback "$(services "$failing")" "infra: web: failed: its deployment ended ROLLBACK_FAILED: ${nothing/notification-worker/web}
infra: web: deployments: PRIMARY stg-web:7 FAILED, 0 of 1 running, 3 failed
infra: web: last stopped task, of ecs-svc/4980306466373577095, at 2026-12-21T12:05:30.000000+09:00: EssentialContainerExited: Essential container in task exited
infra: web: container web: exit code 1: no reason given
infra: web: container collector: exit code -: OutOfMemoryError: Container killed due to memory usage" report

if [ "$failures" -ne 0 ]; then
  exit 1
fi
echo "infra_steady_test: $cases cases passed"
