#!/usr/bin/env bash
# Tests for tools/scripts/infra-alarms.sh: every service, dead-letter queue,
# and rule has an alarm, the target of every rule and every schedule of a
# job keeps what it cannot deliver, and every alarm reaches the topic of the
# alarms, and so does a task of a job that fails. The facts are
# those of the rehearsal of the sample contexts; nothing here runs Terraform
# or reaches the emulator.
#
# Usage: tools/tests/infra_alarms_test.sh   (`make test-infra-alarms` runs it)
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/infra-alarms-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

mkdir -p "$tmp/infra/live/stg/monitoring"
touch "$tmp/infra/live/stg/env.hcl" "$tmp/infra/live/stg/monitoring/terragrunt.hcl"

tab=$(printf '\t')
prefix=arn:aws:sns:ap-northeast-1:000000000000
topic=$prefix:stg-alarms
sqs=arn:aws:sqs:ap-northeast-1:000000000000
key=arn:aws:kms:ap-northeast-1:000000000000:key/662e0da2-321b-43af-8182-e88bcca2d5ed
# The facts of the samples, as verify_alarms in tools/scripts/infra.sh read
# them from the emulator: a classic alarm names its dimensions, an alarm of
# metric math those of each of its metrics, and a PromQL alarm none.
facts=$(
  cat << EOF
service facility
service notification-worker
service reservation
service reservation-relay
service web
dead-letter notification-events-dlq
target contexts notification-events $sqs:notification-events $sqs:notification-events-undelivered 86400/185
target default stg-deployment-failed $topic $sqs:stg-deployment-failed-undelivered 86400/185
allow queue:notification-events-undelivered events.amazonaws.com sqs:SendMessage
allow queue:stg-deployment-failed-undelivered events.amazonaws.com sqs:SendMessage
topic $topic $key
allow topic cloudwatch.amazonaws.com sns:Publish
allow topic events.amazonaws.com sns:Publish
allow key cloudwatch.amazonaws.com kms:GenerateDataKey*
allow key cloudwatch.amazonaws.com kms:Decrypt
allow key events.amazonaws.com kms:GenerateDataKey*
allow key events.amazonaws.com kms:Decrypt
alarm stg-database-1-capacity $topic $topic
watches stg-database-1-capacity DBInstanceIdentifier=stg-1
alarm stg-database-1-connections $topic $topic
watches stg-database-1-connections DBInstanceIdentifier=stg-1
alarm stg-database-1-cpu $topic $topic
watches stg-database-1-cpu DBInstanceIdentifier=stg-1
alarm stg-outbox-reservation-relay-age $topic $topic
alarm stg-outbox-reservation-relay-silent $topic $topic
alarm stg-queue-notification-events-age $topic $topic
watches stg-queue-notification-events-age QueueName=notification-events
alarm stg-queue-notification-events-dlq-age $topic $topic
watches stg-queue-notification-events-dlq-age QueueName=notification-events-dlq
alarm stg-queue-notification-events-dlq-messages $topic $topic
watches stg-queue-notification-events-dlq-messages QueueName=notification-events-dlq
alarm stg-queue-notification-events-undelivered-age $topic $topic
watches stg-queue-notification-events-undelivered-age QueueName=notification-events-undelivered
alarm stg-queue-notification-events-undelivered-messages $topic $topic
watches stg-queue-notification-events-undelivered-messages QueueName=notification-events-undelivered
alarm stg-queue-stg-deployment-failed-undelivered-age $topic $topic
watches stg-queue-stg-deployment-failed-undelivered-age QueueName=stg-deployment-failed-undelivered
alarm stg-queue-stg-deployment-failed-undelivered-messages $topic $topic
watches stg-queue-stg-deployment-failed-undelivered-messages QueueName=stg-deployment-failed-undelivered
alarm stg-rule-notification-events-lost-events $topic $topic
watches stg-rule-notification-events-lost-events RuleName=notification-events
watches stg-rule-notification-events-lost-events EventBusName=contexts
alarm stg-rule-stg-deployment-failed-lost-events $topic $topic
watches stg-rule-stg-deployment-failed-lost-events RuleName=stg-deployment-failed
alarm stg-service-facility-tasks $topic $topic
watches stg-service-facility-tasks ServiceName=facility
watches stg-service-facility-tasks ClusterName=stg
watches stg-service-facility-tasks ServiceName=facility
watches stg-service-facility-tasks ClusterName=stg
alarm stg-service-notification-worker-tasks $topic $topic
watches stg-service-notification-worker-tasks ServiceName=notification-worker
watches stg-service-notification-worker-tasks ClusterName=stg
watches stg-service-notification-worker-tasks ClusterName=stg
watches stg-service-notification-worker-tasks ServiceName=notification-worker
alarm stg-service-reservation-relay-tasks $topic $topic
watches stg-service-reservation-relay-tasks ServiceName=reservation-relay
watches stg-service-reservation-relay-tasks ClusterName=stg
watches stg-service-reservation-relay-tasks ClusterName=stg
watches stg-service-reservation-relay-tasks ServiceName=reservation-relay
alarm stg-service-reservation-tasks $topic $topic
watches stg-service-reservation-tasks ServiceName=reservation
watches stg-service-reservation-tasks ClusterName=stg
watches stg-service-reservation-tasks ClusterName=stg
watches stg-service-reservation-tasks ServiceName=reservation
alarm stg-service-web-tasks $topic $topic
watches stg-service-web-tasks ServiceName=web
watches stg-service-web-tasks ClusterName=stg
watches stg-service-web-tasks ClusterName=stg
watches stg-service-web-tasks ServiceName=web
alarm stg-web-server-errors $topic $topic
watches stg-web-server-errors LoadBalancer=app/stg-web/84d24bff356c6c7f
watches stg-web-server-errors LoadBalancer=app/stg-web/84d24bff356c6c7f
watches stg-web-server-errors LoadBalancer=app/stg-web/84d24bff356c6c7f
alarm stg-web-unhealthy-targets $topic $topic
watches stg-web-unhealthy-targets TargetGroup=targetgroup/stg-web/29e6a0e2a7b808d2
watches stg-web-unhealthy-targets LoadBalancer=app/stg-web/84d24bff356c6c7f
deployment stg-deployment-failed $topic
schedule stg-reservation remind-organizers $sqs:reservation-events $sqs:reservation-jobs-undelivered 3600/185
alarm stg-queue-reservation-jobs-undelivered-age $topic $topic
watches stg-queue-reservation-jobs-undelivered-age QueueName=reservation-jobs-undelivered
alarm stg-queue-reservation-jobs-undelivered-messages $topic $topic
watches stg-queue-reservation-jobs-undelivered-messages QueueName=reservation-jobs-undelivered
EOF
)

cases=0
failures=0
# expect <case> <facts> <expected output> <expected status> [<directory>]
expect() {
  local name="$1" got status
  cases=$((cases + 1))
  tr ' ' "$tab" <<< "$2" > "$tmp/facts"
  got=$(cd "$tmp" && "$root/tools/scripts/infra-alarms.sh" "${5:-infra/live/stg}" facts 2>&1)
  status=$?
  if [ "$got" != "$3" ] || [ "$status" -ne "$4" ]; then
    printf 'FAIL %s (status %s, want %s)\n--- got\n%s\n--- want\n%s\n' "$name" "$status" "$4" "$got" "$3"
    failures=$((failures + 1))
  fi
}

at=infra/live/stg/monitoring/terragrunt.hcl:1

# The alarms of the samples hold.
expect samples "$facts" "" 0

# A service without the alarm on its tasks, and a new service that nobody
# watches.
expect service "$(grep -v 'ServiceName=web$' <<< "$facts")
service other" "$(
  cat << EOF
$at: [rehearse/alarms] the service web has no alarm on its tasks: every service of the cluster has one (infra/modules/monitoring, TPL-0035)
$at: [rehearse/alarms] the service other has no alarm on its tasks: every service of the cluster has one (infra/modules/monitoring, TPL-0035)
EOF
)" 1

# A dead-letter queue and a rule without their alarms. The alarm on the age
# of the queue watches another queue than the dead-letter queue.
expect queue-and-rule "$(grep -v -e 'QueueName=notification-events-dlq$' -e 'RuleName=notification-events$' <<< "$facts")" "$(
  cat << EOF
$at: [rehearse/alarms] the dead-letter queue notification-events-dlq has no alarm: a message there is an event that its consumer gave up on (infra/modules/monitoring, TPL-0035)
$at: [rehearse/alarms] the rule notification-events of the bus contexts has no alarm on the events that it could neither deliver nor keep (infra/modules/monitoring, TPL-0035)
EOF
)" 1

# A target without a dead-letter queue, and one without a retry policy: a
# new rule of another bus, and the rule of a failed deployment.
expect target "$(grep -v '^target default' <<< "$facts")
target default stg-deployment-failed $topic $sqs:stg-deployment-failed-undelivered -
target other other-events $sqs:other-events - 3600/10" "$(
  cat << EOF
$at: [rehearse/alarms] the target $topic of the rule stg-deployment-failed of the bus default has no retry policy of its own: the modules name one, so that a change of the defaults of EventBridge changes nothing (TPL-0035)
$at: [rehearse/alarms] the target $sqs:other-events of the rule other-events of the bus other has no dead-letter queue: an event that it cannot deliver is lost (TPL-0035)
$at: [rehearse/alarms] the rule other-events of the bus other has no alarm on the events that it could neither deliver nor keep (infra/modules/monitoring, TPL-0035)
EOF
)" 1

# A schedule of a job without a dead-letter queue and without a retry
# policy, and one whose dead-letter queue has no alarm (TPL-0036).
expect schedule "$(grep -v -e 'QueueName=reservation-jobs-undelivered$' <<< "$facts")
schedule stg-reservation close-the-day $sqs:reservation-events - -" "$(
  cat << EOF
$at: [rehearse/alarms] the dead-letter queue reservation-jobs-undelivered of the schedule remind-organizers has no alarm: a message there is an invocation of a job that Scheduler could not hand over (infra/modules/monitoring, TPL-0036)
$at: [rehearse/alarms] the schedule close-the-day of the group stg-reservation has no dead-letter queue: an invocation of its job that Scheduler cannot hand over is lost (infra/modules/job-schedules, TPL-0036)
$at: [rehearse/alarms] the schedule close-the-day of the group stg-reservation has no retry policy of its own: the module names one, so that a change of the defaults of Scheduler changes nothing (infra/modules/job-schedules, TPL-0036)
EOF
)" 1

# A job of the way task (TPL-0036): its schedule starts a task on the
# cluster, and the rule of the failed jobs sends its failures to the topic,
# with the dead-letter queue of its target and their alarms. Without that
# rule, or with a rule that sends elsewhere, a job that fails goes unseen.
ecs=arn:aws:ecs:ap-northeast-1:000000000000
tasks="$facts
schedule stg-reservation close-the-day $ecs:cluster/stg $sqs:reservation-jobs-undelivered 3600/185
target default stg-job-failed $topic $sqs:stg-job-failed-undelivered 86400/185
allow queue:stg-job-failed-undelivered events.amazonaws.com sqs:SendMessage
alarm stg-queue-stg-job-failed-undelivered-messages $topic $topic
watches stg-queue-stg-job-failed-undelivered-messages QueueName=stg-job-failed-undelivered
alarm stg-rule-stg-job-failed-lost-events $topic $topic
watches stg-rule-stg-job-failed-lost-events RuleName=stg-job-failed
job-failure stg-job-failed $topic"
expect task "$tasks" "" 0
expect task-without-rule "$(grep -v '^job-failure' <<< "$tasks")
job-failure stg-job-failed $prefix:other" "$(
  cat << EOF
$at: [rehearse/alarms] the schedule close-the-day of the group stg-reservation starts a task of ECS, and no rule of the default bus sends a task that fails to the topic stg-alarms: a job that fails goes unseen (infra/modules/monitoring, TPL-0036)
EOF
)" 1

# The dead-letter queue of a target without its alarms, and one whose policy
# lets EventBridge do anything but send. A wildcard of SQS covers the action.
expect target-queue "$(grep -v -e 'QueueName=notification-events-undelivered$' -e '^allow queue:' <<< "$facts")
allow queue:notification-events-undelivered events.amazonaws.com sqs:*
allow queue:stg-deployment-failed-undelivered events.amazonaws.com sqs:ReceiveMessage
allow queue:stg-deployment-failed-undelivered cloudwatch.amazonaws.com sqs:SendMessage" "$(
  cat << EOF
$at: [rehearse/alarms] the dead-letter queue notification-events-undelivered of the rule notification-events has no alarm: a message there is an event that the bus could not deliver (infra/modules/monitoring, TPL-0035)
$at: [rehearse/alarms] the policy of the dead-letter queue stg-deployment-failed-undelivered of the rule stg-deployment-failed does not let events.amazonaws.com send to it (sqs:SendMessage): an event that the rule cannot deliver is lost (TPL-0035)
EOF
)" 1

# An alarm without the topic on ALARM, and one without it on OK.
expect actions "$(grep -v -e '^alarm stg-service-web-tasks ' -e '^alarm stg-outbox' <<< "$facts")
alarm stg-service-web-tasks - $topic
alarm stg-outbox-reservation-relay-age $topic,$prefix:other $prefix:other" "$(
  cat << EOF
$at: [rehearse/alarms] the alarm stg-service-web-tasks does not notify the topic stg-alarms when it goes to ALARM
$at: [rehearse/alarms] the alarm stg-outbox-reservation-relay-age does not notify the topic stg-alarms when it goes back to OK
EOF
)" 1

# A topic whose policy lets neither CloudWatch nor EventBridge publish, and a
# key that EventBridge may not use. A wildcard of the service covers the
# action.
expect policies "$(grep -v -e '^allow topic' -e '^allow key events' <<< "$facts")
allow topic * sns:*
allow key events.amazonaws.com kms:*" "$(
  cat << EOF
$at: [rehearse/alarms] the policy of the topic stg-alarms does not let cloudwatch.amazonaws.com publish (sns:Publish): what it sends would not arrive
$at: [rehearse/alarms] the policy of the topic stg-alarms does not let events.amazonaws.com publish (sns:Publish): what it sends would not arrive
EOF
)" 1
expect key "$(grep -v '^allow key events.amazonaws.com kms:Decrypt' <<< "$facts")" "$(
  cat << EOF
$at: [rehearse/alarms] the policy of the key of the topic stg-alarms does not let events.amazonaws.com use it (kms:GenerateDataKey* and kms:Decrypt): SNS refuses what it publishes to the encrypted topic
EOF
)" 1

# A topic without encryption, and no rule of a failed deployment.
expect topic "$(grep -v -e '^topic' -e '^allow key' -e '^deployment' <<< "$facts")
topic $topic -
deployment stg-deployment-failed $prefix:other" "$(
  cat << EOF
$at: [rehearse/alarms] the topic stg-alarms is not encrypted with a key of the account (infra/modules/monitoring)
$at: [rehearse/alarms] no rule of the default bus sends SERVICE_DEPLOYMENT_FAILED of ECS to the topic stg-alarms: a failed deployment goes unseen (infra/modules/monitoring)
EOF
)" 1

# No topic at all.
expect no-topic "$(grep -v -e '^topic' -e '^allow topic' -e '^allow key' <<< "$facts")" "$at: [rehearse/alarms] there is no topic stg-alarms: the alarms notify nobody (infra/modules/monitoring)" 1

# Nothing read: no alarm and no topic, at env.hcl in an environment without
# the unit monitoring.
mkdir -p "$tmp/infra/live/prd"
touch "$tmp/infra/live/prd/env.hcl"
expect empty "" "$(
  cat << 'EOF'
infra/live/prd/env.hcl:1: [rehearse/alarms] no alarm of prd in CloudWatch: the rehearsal read none, so it proves nothing about the alarms (infra/modules/monitoring)
infra/live/prd/env.hcl:1: [rehearse/alarms] there is no topic prd-alarms: the alarms notify nobody (infra/modules/monitoring)
EOF
)" 1 infra/live/prd

if [ "$failures" -ne 0 ]; then
  exit 1
fi
echo "infra_alarms_test: $cases cases passed"
