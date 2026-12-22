# What tools/scripts/smoke-deployed.sh reads from the answers of AWS.
#
# Usage: jq -r --arg mode leftovers --arg now <seconds> -f smoke-deployed.jq < <ListUsers>
#            the user name of each user of the smoke test that is older than
#            an hour: the run that created it is over
#        jq -r --arg mode sent --arg about <id> -f smoke-deployed.jq < <FilterLogEvents>
#            two lines: the number of mails about <id> whose sending the log
#            names, and what the lines about <id> that did not succeed say
#
# A user of the smoke test has the address
# success+smoke-<seconds>-<hex>@simulator.amazonses.com, which holds the time
# at which the run created it, in seconds since the epoch.
#
# The record of the sending of a mail is the line of its use case, which
# usecase.ChangeWithoutResult writes in the context that sends the mail
# (backend/internal/platform/usecase, TPL-0035): msg "use case", the id of
# the aggregate that the mail is about in aggregate_id, the fact whose mail it
# is in fact_id, and the outcome. A use case of a mail succeeds when it sent
# the mail, or when the mail of the fact was sent before; an event that comes
# again writes the line again, with the same fact. So the number of mails is
# the number of facts about <id> whose use case succeeded, and a line about
# another aggregate never counts.

def leftovers($now):
  (.Users // [])[]
  | select(((.Attributes // []) | map(select(.Name == "email") | .Value) | first // "")
      | capture("^success\\+smoke-(?<at>[0-9]+)-[0-9a-f]+@simulator\\.amazonses\\.com$")
      | (.at | tonumber) < $now - 3600)
  | .Username;

def lines($about):
  [(.events // [])[] | .message | fromjson? | objects
    | select(.msg == "use case" and .aggregate_id == $about and (.fact_id // "") != "")];

def sent($about):
  lines($about) as $lines
  | ($lines | map(select(.outcome == "succeeded") | .fact_id) | unique | length),
    ($lines | map(select(.outcome != "succeeded") | "\(.use_case // "?") \(.outcome // "?") (event \(.event_id // "?"))")
      | unique | join("; "));

$ARGS.named as $args
| if $args.mode == "leftovers" then leftovers($args.now | tonumber)
  elif $args.mode == "sent" then sent($args.about)
  else error("mode: leftovers or sent") end
