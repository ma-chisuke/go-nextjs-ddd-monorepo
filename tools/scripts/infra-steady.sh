#!/usr/bin/env bash
# Whether every service of a cluster is steady on the deployment that the
# apply of a deployment started (TPL-0035): the fifth step of `infra.sh
# deploy`. The services are those that Amazon ECS lists in the cluster, so a
# service of a new unit is covered without an edit here.
#
# tools/scripts/infra-steady.jq gives the verdict on each service: failed,
# when a service deployment created after the apply began was rolled back
# or stopped, or a deployment of the service is FAILED; steady, when the last
# of those service deployments is SUCCESSFUL, or there is none, and the
# service has one deployment, COMPLETED, with as many tasks running as it
# wants, none included; in progress otherwise. A service that ECS rolled
# back runs its old task definition with one COMPLETED deployment, as a
# steady service does, and only its service deployment says that the new
# one failed. The waiter `aws ecs wait services-stable` asks for one
# deployment and as many tasks as wanted, so it reads such a service as
# stable; this script polls by itself.
#
# Usage: infra-steady.sh wait <cluster> <since> <seconds>
#            poll the services of the cluster every 15 seconds, until none is
#            in progress or for <seconds> at most; print each service that is
#            not steady, with its deployments, its last events, and why its
#            last stopped task stopped, and fail if there is one
#        infra-steady.sh verdict < <services>
#            one line for each service, separated by tabs: steady, failed, or
#            in-progress, its name, its deployments, and why
#        infra-steady.sh report < <services>
#            the lines that a person reads for each service that is not steady
#   <cluster>   the name or the ARN of the cluster
#   <since>     the time before the apply, in seconds since the epoch
#   <services>  JSON: {"since": <since>, "services": [the services of
#               DescribeServices, each with "serviceDeployments", those of
#               ListServiceDeployments created after <since>, and, for the
#               report, "stoppedTasks", its stopped tasks of DescribeTasks]}
#
# `wait` reaches AWS with the credentials and the Region of the environment
# (AWS_REGION). The role that deploys needs ecs:ListServices,
# ecs:DescribeServices, ecs:ListServiceDeployments, ecs:ListTasks, and
# ecs:DescribeTasks.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)

verdict() {
  jq -r --arg mode verdict -f "$here/infra-steady.jq"
}

report() {
  jq -r --arg mode report -f "$here/infra-steady.jq"
}

# describe <cluster> <since> <directory>: the services of the cluster, with
# the service deployments of each since <since>, as the input of verdict.
describe() {
  local cluster="$1" since="$2" dir="$3" name
  aws ecs list-services --cluster "$cluster" --output json | jq -r '.serviceArns[]' > "$dir/arns"
  # describe-services takes ten services at a time.
  xargs -r -n 10 aws ecs describe-services --cluster "$cluster" --output json --services < "$dir/arns" \
    | jq -c '.services[]' > "$dir/services"
  jq -r '.serviceName' "$dir/services" | while IFS= read -r name; do
    aws ecs list-service-deployments --cluster "$cluster" --service "$name" --created-at "after=$since" --output json \
      | jq -c --arg name "$name" '{name: $name, serviceDeployments: .serviceDeployments}'
  done > "$dir/deployments"
  jq -n --argjson since "$since" --slurpfile services "$dir/services" --slurpfile deployments "$dir/deployments" '
    {since: $since, services: [$services[] | .serviceName as $name
      | . + {serviceDeployments: [$deployments[] | select(.name == $name) | .serviceDeployments[]]}]}'
}

# stopped <cluster> <directory>: adds to the services that are not steady the
# stopped tasks that ECS still lists for them, a hundred at most.
stopped() {
  local cluster="$1" dir="$2" name arns
  : > "$dir/stopped"
  awk -F '\t' '$1 != "steady" { print $2 }' "$dir/verdict" | while IFS= read -r name; do
    arns=$(aws ecs list-tasks --cluster "$cluster" --service-name "$name" --desired-status STOPPED --output json \
      | jq -r '.taskArns[:100][]')
    [ -n "$arns" ] || continue
    printf '%s\n' "$arns" | xargs aws ecs describe-tasks --cluster "$cluster" --output json --tasks \
      | jq -c --arg name "$name" '{name: $name, tasks: .tasks}'
  done > "$dir/stopped"
  jq --slurpfile stopped "$dir/stopped" '.services |= map(.serviceName as $name
    | . + {stoppedTasks: [$stopped[] | select(.name == $name) | .tasks[]]})' "$dir/services.json" > "$dir/report.json"
}

wait_steady() {
  local cluster="$1" since="$2" seconds="$3" name deadline waiting previous="" total bad
  name=${cluster##*/}
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  deadline=$(($(date +%s) + seconds))
  while :; do
    describe "$cluster" "$since" "$work" > "$work/services.json"
    verdict < "$work/services.json" > "$work/verdict"
    waiting=$(awk -F '\t' '$1 == "in-progress" { print $2 }' "$work/verdict" | paste -s -d ' ' -)
    if [ -z "$waiting" ] || [ "$(date +%s)" -ge "$deadline" ]; then
      break
    fi
    if [ "$waiting" != "$previous" ]; then
      echo "infra: waiting until these services of $name are steady: $waiting"
      previous=$waiting
    fi
    sleep 15
  done
  total=$(wc -l < "$work/verdict" | tr -d ' ')
  bad=$(awk -F '\t' '$1 != "steady" { print $2 }' "$work/verdict" | paste -s -d ' ' -)
  if [ "$total" -eq 0 ]; then
    echo "infra: the cluster $name has no service to wait for"
    return 0
  fi
  if [ -z "$bad" ]; then
    echo "infra: every service of $name is steady ($total)"
    return 0
  fi
  stopped "$cluster" "$work"
  report < "$work/report.json" >&2
  echo "infra: the services of $name that are not steady, after a wait of $seconds seconds at most: $bad. What to do: docs/guides/alarms.md#a-deployment-failed" >&2
  return 1
}

case "${1:-}" in
  wait)
    [ "$#" -eq 4 ] || {
      echo "usage: infra-steady.sh wait <cluster> <since> <seconds>" >&2
      exit 2
    }
    wait_steady "$2" "$3" "$4"
    ;;
  verdict)
    verdict
    ;;
  report)
    report
    ;;
  *)
    echo "usage: infra-steady.sh wait <cluster> <since> <seconds>|verdict|report" >&2
    exit 2
    ;;
esac
