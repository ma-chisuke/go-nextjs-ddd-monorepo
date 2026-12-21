# The scheduled actions of the working hours (TPL-0034) of the services of
# one cluster, as tools/scripts/infra-hours.sh reads them: a line for each
# service that has the action <service>-<action>, with the minimum and the
# maximum capacity that the action sets, separated by tabs. An action of
# another cluster, of another dimension, or without a minimum is left out.
#
# Usage: jq -r --arg cluster <name> --arg action start|stop -f tools/scripts/infra-hours.jq <actions>
#   <actions>  the output of `aws application-autoscaling
#              describe-scheduled-actions --service-namespace ecs`

("service/" + $cluster + "/") as $prefix
| (.ScheduledActions // [])[]
| select(.ScalableDimension == "ecs:service:DesiredCount" and (.ResourceId // "" | startswith($prefix)))
| (.ResourceId | ltrimstr($prefix)) as $service
| select(.ScheduledActionName == $service + "-" + $action and .ScalableTargetAction.MinCapacity != null)
| [$service, .ScalableTargetAction.MinCapacity, (.ScalableTargetAction.MaxCapacity // .ScalableTargetAction.MinCapacity)]
| @tsv
