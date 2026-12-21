# The verdict on each service of a cluster after the apply of a deployment,
# and the lines that a person reads for each service that is not steady
# (tools/scripts/infra-steady.sh, which says what the input holds).
#
# Usage: jq -r --arg mode verdict|report -f tools/scripts/infra-steady.jq <services>
#
# A service is
#   failed       when a service deployment created after the apply began was
#                rolled back or stopped (ROLLBACK_REQUESTED,
#                ROLLBACK_IN_PROGRESS, ROLLBACK_SUCCESSFUL, ROLLBACK_FAILED,
#                STOP_REQUESTED, STOPPED), or when a deployment of the service
#                is FAILED;
#   steady       when the last service deployment created after the apply
#                began is SUCCESSFUL, or there is none, and the service has
#                one deployment, the PRIMARY one, COMPLETED, with as many tasks
#                running as the service wants: none, for a service that wants
#                none;
#   in progress  otherwise.
# A service that ECS rolled back runs its old task definition with one
# COMPLETED deployment, as a steady service does: its service deployment
# alone says that the new one failed. A rollback can start a service
# deployment of its own, after the one that failed, which ends SUCCESSFUL;
# so one service deployment that failed fails the service. A service that is
# being deleted (DRAINING) is not judged.

# Seconds since the epoch, from a time of the AWS CLI: ISO 8601 with a
# fraction and an offset, as the CLI prints it, or a number.
def epoch:
  if type == "number" then .
  else
    (capture("^(?<day>[0-9]{4}-[0-9]{2}-[0-9]{2})[T ](?<time>[0-9]{2}:[0-9]{2}:[0-9]{2})([.][0-9]+)?(?<zone>Z|[+-][0-9]{2}:?[0-9]{2})?$")
      // error("not a time: \(.)")) as $t
    | ($t.day + "T" + $t.time + "Z" | fromdateiso8601)
      - (($t.zone // "Z") | if . == "Z" then 0 else
          capture("^(?<sign>[+-])(?<h>[0-9]{2}):?(?<m>[0-9]{2})$")
          | (if .sign == "+" then 1 else -1 end) * ((.h | tonumber) * 3600 + (.m | tonumber) * 60)
        end)
  end;

def revision: (. // "-") | split("/") | last;

def ended: IN("ROLLBACK_REQUESTED", "ROLLBACK_IN_PROGRESS", "ROLLBACK_SUCCESSFUL", "ROLLBACK_FAILED",
  "STOP_REQUESTED", "STOPPED");

def deployments:
  [(.deployments // [])[]
    | "\(.status) \(.taskDefinition | revision) \(.rolloutState // "-"), \(.runningCount // 0) of \(.desiredCount // 0) running"
      + (if (.failedTasks // 0) > 0 then ", \(.failedTasks) failed" else "" end)]
  | if length == 0 then "none" else join("; ") end;

def judged: [(.services // [])[] | select((.status // "ACTIVE") == "ACTIVE")] | sort_by(.serviceName)[];

# The service deployments created after the apply began, the oldest first.
def recent($since):
  [(.serviceDeployments // [])[] | select((.createdAt // $since | epoch) >= $since)]
  | sort_by(.createdAt // $since | epoch);

# The verdict on one service, and why.
def verdict($since):
  recent($since) as $recent
  | ([$recent[] | select(.status | ended)] | first) as $ended
  | ($recent | last) as $last
  | (.deployments // []) as $all
  | ($all | map(select(.status == "PRIMARY")) | first) as $primary
  | if $ended != null then
      ["failed", "its deployment ended \($ended.status): \($ended.statusReason // "no reason given")"]
    elif any($all[]; .rolloutState == "FAILED") then
      ["failed", "a deployment is FAILED: \([$all[] | select(.rolloutState == "FAILED") | .rolloutStateReason // "no reason given"] | first)"]
    elif ($last == null or $last.status == "SUCCESSFUL") and ($all | length) == 1 and $primary != null
      and $primary.rolloutState == "COMPLETED" and .runningCount == .desiredCount then
      ["steady", if $last == null then "no deployment since the apply began" else "its deployment is SUCCESSFUL" end]
    elif $last != null and $last.status != "SUCCESSFUL" then
      ["in-progress", "its deployment is \($last.status)"]
    elif ($all | length) != 1 then
      ["in-progress", "\($all | length) deployments"]
    elif $primary == null or $primary.rolloutState != "COMPLETED" then
      ["in-progress", "the PRIMARY deployment is \($primary.rolloutState // "missing")"]
    else
      ["in-progress", "\(.runningCount // 0) of \(.desiredCount // 0) tasks running"]
    end;

# The lines of one service that is not steady: why, its deployments, its
# five last events, and its last stopped task, with the reason of each
# container that has one. The last stopped task is the last of those that ECS
# still lists and that tell why: for a service in progress, a task of a
# deployment that is not COMPLETED; for a service that failed, a task of the
# deployment that is FAILED, or, once ECS has rolled the service back and
# dropped that deployment, a task of another task definition than the one
# that the service runs again. A task names the deployment that started it
# (startedBy, ecs-svc/<id>). After a rollback, the last task to stop can be an
# old one that the rollback replaced. When no task tells why, the last of all.
def report($verdict; $why):
  "infra: \(.serviceName): " as $at
  | .taskDefinition as $runs
  | [(.deployments // [])[] | select(.rolloutState == "FAILED") | .id] as $failed
  | [(.deployments // [])[] | select(.rolloutState != "COMPLETED") | .id] as $open
  | ([(.stoppedTasks // [])[] | select(.stoppedAt != null)] | sort_by(.stoppedAt | epoch)) as $stopped
  | (if $verdict != "failed" then [$stopped[] | select(.startedBy | IN($open[]))]
    elif $failed != [] then [$stopped[] | select(.startedBy | IN($failed[]))]
    else [$stopped[] | select(.taskDefinitionArn != $runs)]
    end
    | if length > 0 then . else $stopped end | last) as $task
  | ($at + (if $verdict == "failed" then "failed: " else "not steady yet: " end) + $why),
    ($at + "deployments: " + deployments),
    ((.events // [])[:5][] | $at + "event \(.createdAt): \(.message)"),
    if $task == null then $at + "no stopped task is listed"
    else ($at + "last stopped task, of \($task.startedBy // "-"), at \($task.stoppedAt): \($task.stopCode // "-"): \($task.stoppedReason // "no reason given")"),
      (($task.containers // [])[] | select(.exitCode != null or .reason != null)
        | $at + "container \(.name): exit code \(.exitCode // "-"): \(.reason // "no reason given")")
    end;

.since as $since
| judged
| verdict($since) as [$verdict, $why]
| if $mode == "verdict" then [$verdict, .serviceName, deployments, $why] | @tsv
  elif $verdict != "steady" then report($verdict; $why)
  else empty
  end
