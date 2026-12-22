#!/usr/bin/env bash
# The smoke test of an environment in AWS after its deployment (TPL-0035):
# the scenarios of frontend/e2e/ tagged @deployed run in a browser against
# the public entry of the environment, as a user that this script creates in
# the user pool for the run and deletes after it; then the script waits for
# the record of the sending of each mail that they expect, in the log of the
# context that sent it. `infra.sh smoke` reads the address of the site, the
# user pool, and each log group from the outputs of the units, and runs both
# commands. docs/guides/deploy.md#the-smoke-test says what a failure means.
#
# Usage: smoke-deployed.sh scenario <env> <site> <user pool> <records> <results>
#            if a scenario is tagged @deployed and the site answers: delete
#            the users that earlier runs left in the user pool, create the
#            user of this run, of every group of the pool, run the scenarios
#            against the site as that user, and delete the user, also when a
#            scenario fails
#        smoke-deployed.sh wait <context> <log group> <since> <seconds> <records>
#            poll the log group every 10 seconds, until it names the sending
#            of every mail that <records> expects from the context, or for
#            <seconds> at most; fail if a mail is missing
#   <env>        the environment; the script refuses prd
#   <site>       the address of the site, such as https://stg.example.com
#   <user pool>  the ID of the user pool of the environment
#   <records>    the file to which the scenarios add the mails that they
#                expect, a JSON object a line: {"context": <context>,
#                "about": <the id of the aggregate>, "mails": [<subject>...]}
#   <results>    the directory where Playwright writes what a failed
#                scenario leaves behind
#   <since>      a time before the scenarios began, in seconds since the epoch
#
# The user has the address success+smoke-<seconds>-<hex>@simulator.amazonses.com:
# the mailbox simulator of Amazon SES accepts the mail, and the address holds
# the time of the run, so that a later run deletes a user that a run which
# died left behind, once it is an hour old (tools/scripts/smoke-deployed.jq).
# The password is made here for the run, from 24 random bytes, and is stored
# nowhere else: it lives in a file of a directory that only this user can
# read, and leaves with the directory at the end of the run. No command takes
# it as an argument, where another process could read it: the AWS CLI reads
# it from a file (--cli-input-json), Playwright from the file that
# SMOKE_PASSWORD_FILE names, and grep from the file too. In GitHub Actions the
# runner masks it in the log (::add-mask::). Playwright records no trace
# against AWS (frontend/playwright.config.ts); any file of the results that
# holds the password all the same is deleted, and fails the run.
#
# Reaches AWS with the credentials and the Region of the environment
# (AWS_REGION). The role needs cognito-idp:ListUsers, ListGroups,
# AdminCreateUser, AdminSetUserPassword, AdminAddUserToGroup, and
# AdminDeleteUser on the user pool, and logs:FilterLogEvents on the log
# groups of the contexts that send mail: what the role github-smoke may do,
# and nothing else (infra/modules/github-oidc). The AWS CLI alone gets the
# credentials. pnpm, Playwright, and the browser run code that nobody of this
# repository wrote, and need none of them, so they start without (frontend).
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
cd "$here/../.."

guide="docs/guides/deploy.md#the-smoke-test"

refuse_prd() {
  if [ "$1" = prd ]; then
    echo "smoke: the smoke test makes a user, and its scenarios make what a person makes, in the environment that it tests, so it never runs against prd (TPL-0035)" >&2
    exit 1
  fi
}

# frontend <arguments of pnpm>...: pnpm, and through it Playwright and the
# browser, without the credentials of AWS and without what a job of GitHub
# Actions asks a new token with. It keeps a mistake or a curious dependency
# away from them; it is no wall, because a process of the same user can read
# the environment of this script. The wall is the role, which can do no more
# than the test does.
frontend() {
  env -u AWS_ACCESS_KEY_ID -u AWS_SECRET_ACCESS_KEY -u AWS_SESSION_TOKEN -u AWS_PROFILE \
    -u AWS_ROLE_ARN -u AWS_WEB_IDENTITY_TOKEN_FILE -u AWS_CONTAINER_CREDENTIALS_FULL_URI \
    -u AWS_CONTAINER_AUTHORIZATION_TOKEN -u ACTIONS_ID_TOKEN_REQUEST_TOKEN -u ACTIONS_ID_TOKEN_REQUEST_URL \
    pnpm "$@"
}

# The number of scenarios tagged @deployed: those that the configuration of
# Playwright selects when SMOKE_USER is set. Playwright fails a listing that
# finds no test (seen locally with 1.66.1), and a project that make init
# left has none, so --pass-with-no-tests makes that a count of 0. A file of
# scenarios that does not load still fails the listing: the run says why.
tagged() {
  local listing="$1"
  if ! SMOKE_USER=listing frontend --dir frontend exec playwright test --list --pass-with-no-tests --reporter=json \
    > "$listing"; then
    jq -r '.errors[]? | .message // tostring' "$listing" >&2 || true
    echo "smoke: Playwright could not list the scenarios of frontend/e2e/, so none ran" >&2
    return 1
  fi
  jq '[.. | .specs? // empty | .[]] | length' "$listing"
}

# Whether the site answers its health check, which calls no API. Outside the
# working hours of stg its tasks are stopped, and the load balancer answers
# 503.
answers() {
  local site="$1" environment="$2" status
  status=$(curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$site/healthz" || true)
  [ "$status" = 200 ] || {
    echo "smoke: $site/healthz answers ${status:-nothing}, not 200, so no scenario ran and no user was created. Outside the working hours of $environment its tasks are stopped: start them with \`make infra-start ENV=$environment\`, then run \`make smoke-deployed ENV=$environment\` again ($guide)" >&2
    return 1
  }
}

# Deletes each user of the smoke test that is older than an hour: a run
# deletes its own user at its end, so an older one belongs to a run that
# died. A younger one may belong to a run that is under way.
remove_leftovers() {
  local pool="$1" name
  aws cognito-idp list-users --user-pool-id "$pool" --filter 'email ^= "success+smoke-"' --output json \
    | jq -r --arg mode leftovers --arg now "$(date +%s)" -f "$here/smoke-deployed.jq" > "$work/leftovers"
  while IFS= read -r name; do
    aws cognito-idp admin-delete-user --user-pool-id "$pool" --username "$name"
    echo "smoke: deleted the user $name, which a run that died left"
  done < "$work/leftovers"
}

pool=""
user=""
work=""

# At the end of the scenario, whatever ended it: the user goes, then the
# directory with the password.
finish() {
  if [ -n "$user" ]; then
    if aws cognito-idp admin-delete-user --user-pool-id "$pool" --username "$user"; then
      echo "smoke: deleted the user $user"
    else
      echo "smoke: could not delete the user $user; the next run deletes it" >&2
    fi
    user=""
  fi
  [ -z "$work" ] || rm -rf "$work"
}

# Creates the user of the run with the password in the file, confirmed, with
# a verified address, and of every group of the pool, so that a scenario may
# do what any role may. No mail goes out for it (SUPPRESS).
create_user() {
  local address="$1" secret="$2" group
  aws cognito-idp admin-create-user --user-pool-id "$pool" --username "$address" \
    --user-attributes Name=email,Value="$address" Name=email_verified,Value=true \
    --message-action SUPPRESS --output json > /dev/null
  user=$address
  jq -n --arg pool "$pool" --arg user "$address" --rawfile password "$secret" \
    '{UserPoolId: $pool, Username: $user, Password: $password, Permanent: true}' > "$work/password.json"
  aws cognito-idp admin-set-user-password --cli-input-json "file://$work/password.json"
  rm -f "$work/password.json"
  aws cognito-idp list-groups --user-pool-id "$pool" --output json | jq -r '.Groups[].GroupName' > "$work/groups"
  while IFS= read -r group; do
    aws cognito-idp admin-add-user-to-group --user-pool-id "$pool" --username "$address" --group-name "$group"
  done < "$work/groups"
  echo "smoke: created the user $address, of the groups: $(paste -s -d ' ' - < "$work/groups")"
}

# Deletes each file of the results that holds the password, and fails if
# there was one.
scrub() {
  local secret="$1" results="$2" file found=""
  [ -d "$results" ] || return 0
  grep -rlF -f "$secret" "$results" > "$work/leaks" || true
  while IFS= read -r file; do
    rm -f "$file"
    found="$found ${file#"$results/"}"
  done < "$work/leaks"
  if [ -n "$found" ]; then
    echo "smoke: these files of Playwright held the password of the user, and were deleted:$found. Find what put it there: only the sign-in of frontend/e2e/support.ts types it" >&2
    return 1
  fi
}

scenario() {
  local environment="$1" site="$2" records="$4" results="$5" count address secret fence status=0
  pool="$3"
  refuse_prd "$environment"
  : > "$records"
  umask 077
  work=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/smoke.XXXXXX")
  trap finish EXIT
  trap 'exit 130' INT TERM
  [ -x frontend/node_modules/.bin/playwright ] || frontend install --frozen-lockfile
  count=$(tagged "$work/listing")
  if [ "$count" -eq 0 ]; then
    echo "smoke: no scenario of frontend/e2e/ is tagged @deployed, so nothing runs against $environment"
    return 0
  fi
  answers "$site" "$environment"
  export PLAYWRIGHT_BROWSERS_PATH="$PWD/.cache/ms-playwright"
  frontend --dir frontend exec playwright install --no-shell chromium > /dev/null

  secret="$work/password"
  {
    head -c 24 /dev/urandom | base64 | tr -d '/+=\n'
    printf -- '-Aa1'
  } > "$secret"
  if [ "${GITHUB_ACTIONS:-}" = true ]; then
    printf '::add-mask::%s\n' "$(cat "$secret")"
  fi

  remove_leftovers "$pool"
  address="success+smoke-$(date +%s)-$(head -c 4 /dev/urandom | od -An -tx1 | tr -d ' \n')@simulator.amazonses.com"
  create_user "$address" "$secret"

  echo "smoke: running $count scenario(s) tagged @deployed against $site"
  SMOKE_USER="$address" SMOKE_PASSWORD_FILE="$secret" SMOKE_RECORDS="$records" WEB_URL="$site" \
    frontend --dir frontend exec playwright test --output "$results" || status=$?
  scrub "$secret" "$results" || status=1
  finish
  trap - EXIT
  if [ "$status" -ne 0 ]; then
    # The snapshot of the page in error-context.md: the block of YAML
    # between two fences of three backquotes.
    fence=$(printf '\140\140\140')
    if [ -d "$results" ]; then
      find "$results" -name error-context.md | while IFS= read -r file; do
        echo "smoke: what the page showed when the scenario failed (${file#"$results/"}):"
        sed -n "/^${fence}yaml\$/,/^${fence}\$/p" "$file"
      done
    fi
    echo "smoke: a scenario failed against $site; the step that failed is named above. What to do: $guide" >&2
    return 1
  fi
}

wait_mails() {
  local context="$1" group="$2" since="$3" seconds="$4" records="$5" deadline record about expected \
    mails found failed waiting=""
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  jq -c --arg context "$context" 'select(.context == $context)' "$records" > "$work/expected"
  deadline=$(($(date +%s) + seconds))
  while :; do
    : > "$work/sent"
    : > "$work/missing"
    while IFS= read -r record; do
      about=$(jq -r '.about' <<< "$record")
      expected=$(jq '.mails | length' <<< "$record")
      mails=$(jq -r '.mails | join(", ")' <<< "$record")
      # The id goes into a filter pattern: an id of letters, digits, and
      # hyphens alone, as every id of the contexts is, cannot change it.
      if ! [[ $about =~ ^[A-Za-z0-9-]+$ ]]; then
        echo "smoke: a scenario expects mails about \"$about\", which is not an id" >&2
        return 1
      fi
      aws logs filter-log-events --log-group-name "$group" --start-time "$((since * 1000))" \
        --filter-pattern "{ \$.msg = \"use case\" && \$.aggregate_id = \"$about\" }" --output json > "$work/events"
      {
        read -r found
        read -r failed
      } < <(jq -r --arg mode sent --arg about "$about" -f "$here/smoke-deployed.jq" "$work/events")
      if [ "$found" -ge "$expected" ]; then
        echo "smoke: $context sent the $expected mails about $about: $mails" >> "$work/sent"
      else
        echo "smoke: the log group $group names the sending of $found of the $expected mails about $about ($mails)${failed:+; lines that did not succeed: $failed}" >> "$work/missing"
      fi
    done < "$work/expected"
    if ! [ -s "$work/missing" ] || [ "$(date +%s)" -ge "$deadline" ]; then
      break
    fi
    [ -n "$waiting" ] || echo "smoke: waiting for the mails of $context, $seconds seconds at most"
    waiting=yes
    sleep 10
  done
  cat "$work/sent"
  if [ -s "$work/missing" ]; then
    cat "$work/missing" >&2
    echo "smoke: $context did not send every mail within $seconds seconds. What to do: $guide" >&2
    return 1
  fi
}

case "${1:-}" in
  scenario)
    [ "$#" -eq 6 ] || {
      echo "usage: smoke-deployed.sh scenario <env> <site> <user pool> <records> <results>" >&2
      exit 2
    }
    scenario "$2" "$3" "$4" "$5" "$6"
    ;;
  wait)
    [ "$#" -eq 6 ] || {
      echo "usage: smoke-deployed.sh wait <context> <log group> <since> <seconds> <records>" >&2
      exit 2
    }
    wait_mails "$2" "$3" "$4" "$5" "$6"
    ;;
  *)
    echo "usage: smoke-deployed.sh scenario <env> <site> <user pool> <records> <results> | wait <context> <log group> <since> <seconds> <records>" >&2
    exit 2
    ;;
esac
