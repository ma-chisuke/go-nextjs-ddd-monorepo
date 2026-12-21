#!/usr/bin/env bash
# Starts or stops every service of a cluster outside the working hours of its
# environment (TPL-0034), as the scheduled actions do at the start and at the
# end of the hours: the first half of `infra.sh start|stop <environment>`,
# which then waits until every service is steady
# (tools/scripts/infra-steady.sh).
#
# In an environment with working hours, every service has two scheduled
# actions of Application Auto Scaling (infra/modules/web,
# infra/modules/context-service): <service>-start sets the minimum and the
# maximum capacity of its scalable target to the desired count of the
# service, and <service>-stop sets both to 0. For each service of the
# cluster, this script registers the scalable target with the capacity of
# the action, then sets the desired count of the service to its minimum: the
# two calls that an apply makes. RegisterScalableTarget moves the count into
# the new range by itself (Application Auto Scaling API Reference, read on
# 2026-12-21); the second call sets it without counting on that. The next
# scheduled action changes the service again: a service started here stops at
# the next end of the hours, and one stopped here starts at the next start.
#
# A service without the action has no count to go to, as in an environment
# without working hours: the script names every such service and changes
# nothing.
#
# Usage: infra-hours.sh start|stop <cluster>
#   <cluster>  the name or the ARN of the cluster
#
# It reaches AWS with the credentials and the Region of the environment
# (AWS_REGION). It needs ecs:ListServices, ecs:UpdateService,
# application-autoscaling:DescribeScheduledActions, and
# application-autoscaling:RegisterScalableTarget.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)

usage() {
  echo "usage: infra-hours.sh start|stop <cluster>" >&2
  exit 2
}

[ "$#" -eq 2 ] || usage
action=$1
cluster=$2
case "$action" in
  start | stop) ;;
  *) usage ;;
esac
name=${cluster##*/}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The services of the cluster, and the action of each, sorted alike for
# join.
aws ecs list-services --cluster "$cluster" --output json \
  | jq -r '.serviceArns[] | split("/") | last' | LC_ALL=C sort > "$work/services"
aws application-autoscaling describe-scheduled-actions --service-namespace ecs --output json \
  | jq -r --arg cluster "$name" --arg action "$action" -f "$here/infra-hours.jq" \
  | LC_ALL=C sort > "$work/actions"

if [ ! -s "$work/services" ]; then
  echo "infra: the cluster $name has no service to $action"
  exit 0
fi
missing=$(cut -f 1 "$work/actions" | LC_ALL=C comm -23 "$work/services" - | paste -s -d ' ' -)
if [ -n "$missing" ]; then
  echo "infra: these services of $name have no scheduled action <service>-$action, so nothing says how many tasks they run: $missing. The modules web and context-service give one to every service of an environment with working hours: deploy the environment (TPL-0034)" >&2
  exit 1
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
