#!/usr/bin/env bash
# The alarms of an environment, as its unit monitoring applied them
# (infra/modules/monitoring, TPL-0035): what can fail has an alarm, every
# alarm reaches the topic of the alarms, and the target of every rule keeps
# what it cannot deliver.
#
# It is a finding when
#   - a service of the cluster has no alarm that watches its dimension
#     ServiceName,
#   - a dead-letter queue, the target of the redrive policy of a queue, has
#     no alarm that watches its dimension QueueName,
#   - the target of a rule, on any bus, has no dead-letter queue, or no retry
#     policy of its own,
#   - the dead-letter queue of the target of a rule has no alarm that watches
#     its dimension QueueName, or a policy that does not let EventBridge send
#     to it (sqs:SendMessage), so that an event that the rule cannot deliver
#     would be lost after all,
#   - a rule with a target has no alarm that watches its dimension RuleName,
#   - a schedule of Amazon EventBridge Scheduler, the invocations of a job
#     (TPL-0036), has no dead-letter queue, or no retry policy of its own,
#     or its dead-letter queue has no alarm that watches its dimension
#     QueueName, so that an invocation that it could not hand over would go
#     unseen; Scheduler sends to that queue with the role of the schedule,
#     whose policy the tests of infra/modules/job-schedules check,
#   - a schedule starts a task of ECS, a job of the way task (TPL-0036), and
#     no rule of the default bus sends the task state changes of ECS to the
#     topic: Scheduler knows nothing of a task that started and then failed,
#     so its failure would go unseen,
#   - there is no topic <environment>-alarms, or it is not encrypted,
#   - an alarm does not notify the topic when it goes to ALARM, or when it
#     goes back to OK,
#   - the policy of the topic does not let CloudWatch and EventBridge publish
#     (sns:Publish), or the policy of its key does not let them encrypt for it
#     (kms:GenerateDataKey* and kms:Decrypt), so that the alarms or the rule
#     of a failed deployment could not reach it, or
#   - no rule of the default bus sends SERVICE_DEPLOYMENT_FAILED to the topic.
# No alarm at all is a finding too: the rehearsal would prove nothing. The
# conditions of the policies are left to the tests of the modules. The rules
# that AWS manages itself, such as the rule of the archive of a bus, are not
# facts.
#
# The rehearsal reads the facts from AWS Emulator, which keeps the alarms and
# evaluates none (tools/scripts/infra.sh). A finding is at the unit
# monitoring, where the alarms are made, or at env.hcl without it.
#
# Usage: infra-alarms.sh <directory of the environment> <facts>
#   <facts>  one fact a line, separated by tabs, its kind first:
#            service <name>
#            dead-letter <queue name>
#            target <bus> <rule name> <ARN of the target> <ARN of its
#                   dead-letter queue, or "-"> <its retry policy, as
#                   <maximum age>/<maximum attempts>, or "-">
#            topic <ARN> <key, or "-">
#            allow topic|key|queue:<queue name> <service principal> <action>
#            alarm <name> <ARNs of its alarm actions> <ARNs of its OK
#                  actions>, each list joined with commas, "-" for none
#            watches <alarm name> <dimension>=<value>
#            deployment <rule name> <ARN of a target>
#            job-failure <rule name> <ARN of a target>, for a rule of the
#                        default bus on the task state changes of ECS
#            schedule <group> <name> <ARN of its target> <ARN of its
#                     dead-letter queue, or "-"> <its retry policy, as
#                     <maximum age>/<maximum attempts>, or "-">
#
# Run from the root of the repository. Prints the findings, and fails if there
# is one.
set -euo pipefail

environment="${1%/}"
facts="$2"

awk -F '\t' -v environment="$environment" '
  function finding(message) {
    printf "%s:1: [rehearse/alarms] %s\n", place, message
    found = 1
  }
  # Whether an action of a policy covers the one wanted: the same, "*", or
  # the wildcard of its service.
  function covers(action, wanted, prefix) {
    prefix = wanted
    sub(/:.*/, "", prefix)
    return action == wanted || action == "*" || action == prefix ":*"
  }
  function allowed(policy, principal, wanted, i) {
    for (i = 1; i <= allows; i++) {
      if (allow_policy[i] == policy && allow_principal[i] == principal && covers(allow_action[i], wanted)) {
        return 1
      }
    }
    return 0
  }
  function listed(list, arn, n, items, i) {
    n = split(list, items, ",")
    for (i = 1; i <= n; i++) {
      if (items[i] == arn) {
        return 1
      }
    }
    return 0
  }
  BEGIN {
    name = environment
    sub(/.*\//, "", name)
    place = environment "/monitoring/terragrunt.hcl"
    if ((getline line < place) < 0) {
      place = environment "/env.hcl"
    }
    close(place)
    wanted_topic = name "-alarms"
  }
  $1 == "service" {
    services[++service_count] = $2
  }
  $1 == "dead-letter" {
    dead_letters[++dead_letter_count] = $2
  }
  $1 == "target" {
    targets++
    target_bus[targets] = $2
    target_rule[targets] = $3
    target_arn[targets] = $4
    target_dead_letter[targets] = $5
    target_retry[targets] = $6
    if (!(($2 SUBSEP $3) in rule_seen)) {
      rule_seen[$2, $3] = 1
      rules[++rule_count] = $3
      rule_bus[rule_count] = $2
    }
  }
  $1 == "topic" {
    topic = $2
    topic_key = $3
  }
  $1 == "allow" {
    allows++
    allow_policy[allows] = $2
    allow_principal[allows] = $3
    allow_action[allows] = $4
  }
  $1 == "alarm" {
    alarms[++alarm_count] = $2
    alarm_actions[$2] = $3
    ok_actions[$2] = $4
  }
  $1 == "watches" {
    watched[$3] = watched[$3] " " $2
  }
  $1 == "deployment" {
    deployment_target[$3] = deployment_target[$3] " " $2
  }
  $1 == "job-failure" {
    job_failure_target[$3] = job_failure_target[$3] " " $2
  }
  $1 == "schedule" {
    schedules++
    schedule_group[schedules] = $2
    schedule_name[schedules] = $3
    schedule_target[schedules] = $4
    schedule_dead_letter[schedules] = $5
    schedule_retry[schedules] = $6
  }
  END {
    if (alarm_count == 0) {
      finding("no alarm of " name " in CloudWatch: the rehearsal read none, so it proves nothing about the alarms (infra/modules/monitoring)")
    }
    for (i = 1; i <= service_count; i++) {
      if (!(("ServiceName=" services[i]) in watched)) {
        finding("the service " services[i] " has no alarm on its tasks: every service of the cluster has one (infra/modules/monitoring, TPL-0035)")
      }
    }
    for (i = 1; i <= dead_letter_count; i++) {
      if (!(("QueueName=" dead_letters[i]) in watched)) {
        finding("the dead-letter queue " dead_letters[i] " has no alarm: a message there is an event that its consumer gave up on (infra/modules/monitoring, TPL-0035)")
      }
    }
    for (i = 1; i <= targets; i++) {
      where = "the target " target_arn[i] " of the rule " target_rule[i] " of the bus " target_bus[i]
      queue = target_dead_letter[i]
      if (queue == "-" || queue == "") {
        finding(where " has no dead-letter queue: an event that it cannot deliver is lost (TPL-0035)")
      } else {
        sub(/.*:/, "", queue)
        if (!(("QueueName=" queue) in watched)) {
          finding("the dead-letter queue " queue " of the rule " target_rule[i] " has no alarm: a message there is an event that the bus could not deliver (infra/modules/monitoring, TPL-0035)")
        }
        if (!allowed("queue:" queue, "events.amazonaws.com", "sqs:SendMessage")) {
          finding("the policy of the dead-letter queue " queue " of the rule " target_rule[i] " does not let events.amazonaws.com send to it (sqs:SendMessage): an event that the rule cannot deliver is lost (TPL-0035)")
        }
      }
      if (target_retry[i] == "-" || target_retry[i] == "") {
        finding(where " has no retry policy of its own: the modules name one, so that a change of the defaults of EventBridge changes nothing (TPL-0035)")
      }
    }
    for (i = 1; i <= schedules; i++) {
      where = "the schedule " schedule_name[i] " of the group " schedule_group[i]
      queue = schedule_dead_letter[i]
      if (queue == "-" || queue == "") {
        finding(where " has no dead-letter queue: an invocation of its job that Scheduler cannot hand over is lost (infra/modules/job-schedules, TPL-0036)")
      } else {
        sub(/.*:/, "", queue)
        if (!(("QueueName=" queue) in watched)) {
          finding("the dead-letter queue " queue " of the schedule " schedule_name[i] " has no alarm: a message there is an invocation of a job that Scheduler could not hand over (infra/modules/monitoring, TPL-0036)")
        }
      }
      if (schedule_retry[i] == "-" || schedule_retry[i] == "") {
        finding(where " has no retry policy of its own: the module names one, so that a change of the defaults of Scheduler changes nothing (infra/modules/job-schedules, TPL-0036)")
      }
    }
    for (i = 1; i <= rule_count; i++) {
      if (!(("RuleName=" rules[i]) in watched)) {
        finding("the rule " rules[i] " of the bus " rule_bus[i] " has no alarm on the events that it could neither deliver nor keep (infra/modules/monitoring, TPL-0035)")
      }
    }
    if (topic == "") {
      finding("there is no topic " wanted_topic ": the alarms notify nobody (infra/modules/monitoring)")
      exit found
    }
    if (topic_key == "-" || topic_key == "") {
      finding("the topic " wanted_topic " is not encrypted with a key of the account (infra/modules/monitoring)")
    }
    for (i = 1; i <= alarm_count; i++) {
      a = alarms[i]
      if (!listed(alarm_actions[a], topic)) {
        finding("the alarm " a " does not notify the topic " wanted_topic " when it goes to ALARM")
      }
      if (!listed(ok_actions[a], topic)) {
        finding("the alarm " a " does not notify the topic " wanted_topic " when it goes back to OK")
      }
    }
    split("cloudwatch.amazonaws.com events.amazonaws.com", principals, " ")
    for (i = 1; i <= 2; i++) {
      if (!allowed("topic", principals[i], "sns:Publish")) {
        finding("the policy of the topic " wanted_topic " does not let " principals[i] " publish (sns:Publish): what it sends would not arrive")
      }
      if (topic_key != "-" && topic_key != "") {
        if (!allowed("key", principals[i], "kms:GenerateDataKey*") || !allowed("key", principals[i], "kms:Decrypt")) {
          finding("the policy of the key of the topic " wanted_topic " does not let " principals[i] " use it (kms:GenerateDataKey* and kms:Decrypt): SNS refuses what it publishes to the encrypted topic")
        }
      }
    }
    if (!(topic in deployment_target)) {
      finding("no rule of the default bus sends SERVICE_DEPLOYMENT_FAILED of ECS to the topic " wanted_topic ": a failed deployment goes unseen (infra/modules/monitoring)")
    }
    for (i = 1; i <= schedules; i++) {
      if (schedule_target[i] ~ /^arn:[^:]+:ecs:/ && !(topic in job_failure_target)) {
        finding("the schedule " schedule_name[i] " of the group " schedule_group[i] " starts a task of ECS, and no rule of the default bus sends a task that fails to the topic " wanted_topic ": a job that fails goes unseen (infra/modules/monitoring, TPL-0036)")
      }
    }
    exit found
  }
' "$facts"
