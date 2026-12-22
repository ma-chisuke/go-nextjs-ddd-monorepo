#!/usr/bin/env bash
# The scheduled actions of the working hours of an environment (TPL-0034):
# start or stop every service of a cluster outside the hours, or check the
# actions that the units applied.
#
# In an environment with working hours, every service has two scheduled
# actions of Application Auto Scaling (infra/modules/web,
# infra/modules/context-service): <service>-start sets the minimum and the
# maximum capacity of its scalable target to the desired count of the
# service, and <service>-stop sets both to 0.
#
# A job of the way task is no service (TPL-0036): its schedule starts a task
# of its task definition at its time, also outside the hours, and the task
# ends when the job is done, so no action starts or stops it, and neither
# this script nor its check knows it. The database that it needs wakes when
# the job connects, as it does for the first request of a morning.
#
# start|stop does what the start or the end of the hours does, at another
# time: the first half of `infra.sh start|stop <environment>`, which then
# waits until every service is steady (tools/scripts/infra-steady.sh). For
# each service of the cluster, it registers the scalable target with the
# capacity of the action, then sets the desired count of the service to its
# minimum: the two calls that an apply makes. RegisterScalableTarget moves
# the count into the new range by itself (Application Auto Scaling API
# Reference, read on 2026-12-21); the second call sets it without counting
# on that. The next scheduled action changes the service again: a service
# started here stops at the next end of the hours, and one stopped here
# starts at the next start. A service without the action has no count to go
# to, as in an environment without working hours: the script names every
# such service and changes nothing.
#
# verify is the rule rehearse/hours of the rehearsal, which reads the facts
# from AWS Emulator after it applied stg (tools/scripts/infra.sh). It is a
# finding when the env.hcl of the environment names working hours and a
# service of the cluster lacks <service>-start or <service>-stop, when it
# names none and a service has either, and when it names hours and the
# cluster has no service, which would prove nothing. A finding is at
# `working_hours` in env.hcl. The emulator keeps the actions; whether it
# runs them at their time is not proved.
#
# Usage: infra-hours.sh start|stop <cluster>
#          <cluster>  the name or the ARN of the cluster
#        infra-hours.sh verify <directory of the environment> <services> <actions>
#          <services>  the names of the services of the cluster of the
#                      environment, which has its name, one a line
#          <actions>   the output of `aws application-autoscaling
#                      describe-scheduled-actions --service-namespace ecs`
#
# start and stop reach AWS with the credentials and the Region of the
# environment (AWS_REGION). They need ecs:ListServices, ecs:UpdateService,
# application-autoscaling:DescribeScheduledActions, and
# application-autoscaling:RegisterScalableTarget. verify reads files alone;
# run it from the root of the repository.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)

usage() {
  echo "usage: infra-hours.sh start|stop <cluster> | verify <directory of the environment> <services> <actions>" >&2
  exit 2
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# with_action <cluster name> start|stop < <actions>: the services that have
# the action, with its capacity, sorted for join.
with_action() {
  jq -r --arg cluster "$1" --arg action "$2" -f "$here/infra-hours.jq" | LC_ALL=C sort
}

# lacking <services> <with the action>: the services without it.
lacking() {
  cut -f 1 "$2" | LC_ALL=C comm -23 "$1" -
}

verify() {
  local environment="${1%/}" services="$2" actions="$3" name place line action service found=0
  name=$(basename "$environment")
  line=$(grep -n -E '^  working_hours += ' "$environment/env.hcl" | cut -d : -f 1 | head -n 1)
  place="$environment/env.hcl:${line:-1}"
  LC_ALL=C sort -u "$services" > "$work/services"
  for action in start stop; do
    with_action "$name" "$action" < "$actions" > "$work/$action"
  done
  if grep -Eq '^  working_hours += \{' "$environment/env.hcl"; then
    if [ ! -s "$work/services" ]; then
      echo "$place: [rehearse/hours] the cluster $name has no service: the rule would prove nothing"
      found=1
    fi
    for action in start stop; do
      while IFS= read -r service; do
        if [ "$action" = start ]; then
          echo "$place: [rehearse/hours] the service $service of $name has no scheduled action $service-start: it would not run its tasks again at the start of the working hours (TPL-0034). The modules web and context-service give it to every service that they create"
        else
          echo "$place: [rehearse/hours] the service $service of $name has no scheduled action $service-stop: it would run its tasks outside the working hours (TPL-0034). The modules web and context-service give it to every service that they create"
        fi
        found=1
      done < <(lacking "$work/services" "$work/$action")
    done
  else
    for action in start stop; do
      while IFS= read -r service; do
        echo "$place: [rehearse/hours] the service $service of $name has the scheduled action $service-$action, but env.hcl names no working hours, so the service must run all the time (TPL-0034)"
        found=1
      done < <(cut -f 1 "$work/$action")
    done
  fi
  return "$found"
}

change() {
  local action="$1" cluster="$2" name missing service minimum maximum
  name=${cluster##*/}
  aws ecs list-services --cluster "$cluster" --output json \
    | jq -r '.serviceArns[] | split("/") | last' | LC_ALL=C sort > "$work/services"
  aws application-autoscaling describe-scheduled-actions --service-namespace ecs --output json \
    | with_action "$name" "$action" > "$work/actions"

  if [ ! -s "$work/services" ]; then
    echo "infra: the cluster $name has no service to $action"
    return 0
  fi
  missing=$(lacking "$work/services" "$work/actions" | paste -s -d ' ' -)
  if [ -n "$missing" ]; then
    echo "infra: these services of $name have no scheduled action <service>-$action, so nothing says how many tasks they run: $missing. The modules web and context-service give one to every service of an environment with working hours: deploy the environment (TPL-0034)" >&2
    return 1
  fi

  LC_ALL=C join -t "$(printf '\t')" "$work/services" "$work/actions" > "$work/counts"
  while IFS="$(printf '\t')" read -r service minimum maximum; do
    aws application-autoscaling register-scalable-target --service-namespace ecs \
      --scalable-dimension ecs:service:DesiredCount --resource-id "service/$name/$service" \
      --min-capacity "$minimum" --max-capacity "$maximum" --output json < /dev/null > /dev/null
    aws ecs update-service --cluster "$cluster" --service "$service" --desired-count "$minimum" \
      --output json < /dev/null > /dev/null
    echo "infra: $service of $name: desired count $minimum, until its next scheduled action"
  done < "$work/counts"
}

case "${1:-}" in
  start | stop)
    [ "$#" -eq 2 ] || usage
    change "$1" "$2"
    ;;
  verify)
    [ "$#" -eq 4 ] || usage
    verify "$2" "$3" "$4"
    ;;
  *)
    usage
    ;;
esac
