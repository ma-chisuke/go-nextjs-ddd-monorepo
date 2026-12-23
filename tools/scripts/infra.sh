#!/usr/bin/env bash
# The environments in infra/live/ (TPL-0015), through Terragrunt.
#
# Usage: infra.sh lint                 the shape of the tree: the same units
#                                      in every environment, a definition for
#                                      every unit, a unit for every context
#        infra.sh validate             `terraform validate` of every unit,
#                                      without an account
#        infra.sh rehearse             apply stg to AWS Emulator on this
#                                      machine, and plan prd against it
#        infra.sh lock                 write the checksums of the providers in
#                                      infra/live/providers.hcl to
#                                      providers.lock.hcl next to it
#        infra.sh bootstrap <env>      once for an account, with administrator
#                                      access: create the bucket of the state
#                                      and the roles of GitHub Actions
#        infra.sh plan <env>           plan every unit
#        infra.sh deploy <env>         push the images, prepare the database,
#                                      apply every unit, and wait until every
#                                      service is steady
#        infra.sh start <env>          outside the working hours, start every
#                                      service as the start of the hours
#                                      does, and wait until each is steady
#        infra.sh stop <env>           stop every service as the end of the
#                                      working hours does, and wait until
#                                      each is steady
#        infra.sh smoke-inputs <env>   print what the smoke test must know
#                                      of the environment, from the outputs
#                                      of its units; in a job, as outputs of
#                                      the step
#        infra.sh smoke <env>          the smoke test after a deployment: the
#                                      scenarios tagged @deployed against
#                                      the site, then the wait for their
#                                      mails (tools/scripts/smoke-deployed.sh);
#                                      never prd. With the inputs in its
#                                      environment, it reads no state
#
# Run from the root of the repository. Terragrunt copies each unit into
# .cache/terragrunt/ and runs Terraform there, so the tree in infra/live/
# holds no working data. The providers come from the cache that every
# Terraform run of the repository shares (.cache/terraform/plugins).
#
# `bootstrap`, `plan`, `deploy`, `start`, `stop`, `smoke-inputs`, and `smoke` reach AWS with
# the credentials of the environment: in a workflow, those of the role that the job assumed
# (TPL-0018). The provider of each unit refuses every account but the one in
# env.hcl. `deploy` refuses prd outside GitHub Actions: prd changes through
# the workflow, after a person approved the job.
#
# The order of a deployment:
#   1. the unit `registry`, then the images whose tag the registry lacks
#      (tools/scripts/images.sh);
#   2. the units `network`, `database`, and `platform`;
#   3. the task that prepares the database (db/): roles, passwords, and the
#      schema of every context. A schema change must therefore work with the
#      code that still runs (docs/guides/change-a-schema.md);
#   4. every unit. A service whose image tag did not change is left alone;
#   5. the wait until every service of the cluster is steady on the
#      deployment that step 4 started, which fails when one is not
#      (tools/scripts/infra-steady.sh, TPL-0035). The apply of a unit ends
#      when ECS has taken the new task definition, before its tasks run.
#
# `rehearse` does 1, 2, and 4 with the definitions of stg against AWS
# Emulator, without images and without the task: the emulator keeps what
# Terraform creates and runs no containers. It does not do 5: the emulator
# starts a task of a service only when its own registry holds the image, so
# every deployment of the rehearsal fails there (CannotPullContainerError),
# and the step would fail on every service (tools/tests/infra_steady_test.sh
# holds its verdict instead). It compares the rules on port 8080
# of the security groups of the tasks with the lists of infra/callers/
# (TPL-0033), checks that no rule of those groups names an address outside
# the VPC but the HTTPS of the web tasks and of Amazon S3 (TPL-0030), and
# checks that the task definition of every service runs the collector of
# OpenTelemetry beside its process, which sends to it (TPL-0035). It checks
# that every service, dead-letter queue, and rule of the events has an alarm,
# that every schedule of a job keeps what it cannot hand over in a queue
# with an alarm (TPL-0036), and that every alarm and the rule of a failed
# deployment may notify the
# encrypted topic of the alarms (TPL-0035), and that every service has the
# two scheduled actions of the working hours of stg (TPL-0034). It then plans
# prd there, which checks the values of prd/env.hcl against the validations
# of the modules.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

live=infra/live
pins=.cache/terraform/pins

export TG_TF_PATH=terraform
export TG_NON_INTERACTIVE=true
export TG_NO_TIPS=true
export TG_NO_COLOR=true
export TF_PLUGIN_CACHE_DIR="$PWD/.cache/terraform/plugins"
export TF_IN_AUTOMATION=1
export TF_INPUT=0

# Whoever wants the first line of a list reads the whole list (`sed -n 1p`).
# `head -n 1` closes the pipe after one line, and on a slow machine the list
# is then still being written: the writer fails ("Broken pipe"), and under
# pipefail the script with it.
environments() {
  local file
  for file in "$live"/*/env.hcl; do
    [ -f "$file" ] || continue
    file=${file%/env.hcl}
    printf '%s\n' "${file##*/}"
  done
}

# The units of one run install their providers at the same time, and Terraform
# does not guard the shared cache against that. One init of the pinned
# providers, behind the lock of terraform-init.sh, fills the cache first;
# after it, the units only link what the cache holds.
fill_provider_cache() {
  local out
  pins_root
  if ! out=$(tools/scripts/terraform-init.sh "$pins" -backend=false -lockfile=readonly 2>&1); then
    printf '%s\n' "$out" >&2
    echo "infra: cannot install the providers of $live/providers.hcl. If the lines above name the registry or the network, run the same command again; after a change to that file, run \`make infra-lock\`." >&2
    exit 1
  fi
}

# A root module that holds the pinned providers and their lock file under the
# names that Terraform looks for.
pins_root() {
  mkdir -p "$pins"
  cp "$live/providers.hcl" "$pins/versions.tf"
  cp "$live/providers.lock.hcl" "$pins/.terraform.lock.hcl"
}

# run_all <mode> <environment> <Terraform command and its arguments>...
# runs the command in every unit of the environment, in the order of their
# dependencies. The working data of each mode is kept apart, so a validate without a
# backend and a run with one never share an initialized directory. Its
# directory must be named .terragrunt-cache: Terragrunt looks for units in the
# whole repository, and skips only directories of that name, so under another
# name it would take its own copies of the units for units.
run_all() {
  local mode="$1" environment="$2" status=0
  shift 2
  begin_run "$mode" "$environment"
  TG_DOWNLOAD_DIR="$PWD/.cache/terragrunt/$mode/$environment/.terragrunt-cache" \
    terragrunt run --all --log-level error --working-dir "$live/$environment" -- "$@" || status=$?
  end_run "$mode" "$environment" "$status"
}

# Terragrunt initializes a unit once, in its working directory, and trusts a
# directory that looks initialized. A run that is killed in the middle of an
# init, as when a time limit ends it, leaves such a directory without its
# providers, and every later run fails in it: "there is no package for ...
# cached in .terraform/providers". So a run leaves a mark with its process ID
# in the working data of its mode and environment, and takes the mark away
# only when it ends well. A run that finds the mark of a run that is gone
# starts from clean working data. Nothing is lost with it: the state of an
# environment is in its backend, and a validate has none.
begin_run() {
  local data=".cache/terragrunt/$1/$2" owner
  if [ -f "$data/unfinished" ]; then
    owner=$(cat "$data/unfinished" 2> /dev/null || true)
    if [ -z "$owner" ] || [ "$owner" = "$$" ] || ! kill -0 "$owner" 2> /dev/null; then
      rm -rf "$data"
    fi
  fi
  mkdir -p "$data"
  echo "$$" > "$data/unfinished"
}

# end_run <mode> <environment> <status>: returns the status of the run.
end_run() {
  if [ "$3" -eq 0 ]; then
    rm -f ".cache/terragrunt/$1/$2/unfinished"
  fi
  return "$3"
}

# What Terragrunt and Terraform printed, as findings: each line at its unit,
# or at the environment, and a failure of the network named as one
# (tools/scripts/infra-findings.sh).
findings() {
  local rule="$1" environment="$2"
  tools/scripts/infra-findings.sh "$rule" "$live/$environment"
}

# One environment stands for all: `lint` proves that they have the same
# units, and `terraform validate` reads no value of env.hcl. The values are
# checked by the rehearsal, which applies or plans every environment.
validate() {
  local environment log status=0
  environment=$(environments | sed -n 1p)
  fill_provider_cache
  log=$(mktemp)
  if ! INFRA_OFFLINE=1 run_all offline "$environment" validate -no-color > "$log" 2>&1; then
    findings 'terragrunt validate' "$environment" < "$log"
    status=1
  fi
  rm -f "$log"
  return "$status"
}

# The shape of the tree, which Terragrunt does not check. stg and prd must
# differ in the values of env.hcl alone (TPL-0015), so:
#   - every environment has the same units, and every terragrunt.hcl is the
#     same file;
#   - every unit has its definition in _units/, and every definition a unit;
#   - every env.hcl sets the same keys;
#   - the contexts of system.hcl are the commands of backend/cmd/ and the
#     units under contexts/.
lint() {
  local status=0 first="" reference="" environment unit file key
  # Each lookup lets grep read its whole input: with -q it would stop at
  # the first match, and a writer that is still writing would fail the
  # pipeline (pipefail), which would look like a key that is missing.
  finding() {
    printf '%s:1: [infra-live] %s\n' "$1" "$2"
    status=1
  }
  units_of() {
    find "$live/$1" -name terragrunt.hcl -not -path '*/.terragrunt-cache/*' \
      | sed -e "s|^$live/$1/||" -e 's|/terragrunt.hcl$||' | sort
  }
  keys_of() {
    sed -n -E 's/^  ([a-z_]+) += .*/\1/p' "$live/$1/env.hcl" | sort
  }

  for environment in $(environments); do
    if [ -z "$first" ]; then
      first=$environment
      reference=$(units_of "$first" | sed -n 1p)
      reference="$live/$first/$reference/terragrunt.hcl"
    fi
    for unit in $(units_of "$environment"); do
      file="$live/$environment/$unit/terragrunt.hcl"
      [ -f "$live/_units/$unit.hcl" ] \
        || finding "$file" "the unit has no definition: add $live/_units/$unit.hcl"
      cmp -s "$file" "$reference" \
        || finding "$file" "every terragrunt.hcl of the tree is the same file: copy $reference"
      [ -f "$live/$first/$unit/terragrunt.hcl" ] \
        || finding "$file" "$first has no unit $unit: every environment has the same units"
    done
    for unit in $(units_of "$first"); do
      [ -f "$live/$environment/$unit/terragrunt.hcl" ] \
        || finding "$live/$environment/env.hcl" "the unit $unit of $first is missing: copy $live/$first/$unit/"
    done
    for key in $(keys_of "$first"); do
      keys_of "$environment" | grep -x "$key" > /dev/null \
        || finding "$live/$environment/env.hcl" "the key $key of $live/$first/env.hcl is missing"
    done
    for key in $(keys_of "$environment"); do
      keys_of "$first" | grep -x "$key" > /dev/null \
        || finding "$live/$environment/env.hcl" "the key $key is not in $live/$first/env.hcl: every env.hcl sets the same keys"
    done
  done
  [ -n "$first" ] || return 0

  while IFS= read -r file; do
    unit=${file#"$live/_units/"}
    unit=${unit%.hcl}
    [ -f "$live/$first/$unit/terragrunt.hcl" ] \
      || finding "$file" "no environment has a unit $unit: add $live/<environment>/$unit/terragrunt.hcl, or remove the definition"
  done < <(find "$live/_units" -name '*.hcl' | sort)

  # The list `contexts` of system.hcl, on one line or on several, with its
  # comments left out.
  local listed commands
  listed=$(awk '/^  contexts += \[/ { open = 1 } open { print } open && /\]/ { exit }' "$live/system.hcl" \
    | sed -E -e 's/(#|\/\/).*//' -e 's/^  contexts += \[//' | tr -d '"[] ' | tr ',' '\n' | sed '/^$/d' | sort)
  # A repository without a context has no backend/cmd/ yet.
  commands=
  if [ -d backend/cmd ]; then
    commands=$(find backend/cmd -mindepth 1 -maxdepth 1 -type d | sed 's|.*/||' | sort)
  fi
  for key in $commands; do
    printf '%s\n' "$listed" | grep -x "$key" > /dev/null \
      || finding "$live/system.hcl" "the context $key of backend/cmd/ is not in \`contexts\`"
    [ -f "$live/_units/contexts/$key.hcl" ] \
      || finding "$live/system.hcl" "the context $key has no unit: add $live/_units/contexts/$key.hcl and $live/<environment>/contexts/$key/terragrunt.hcl"
  done
  for key in $listed; do
    printf '%s\n' "$commands" | grep -x "$key" > /dev/null \
      || finding "$live/system.hcl" "\`contexts\` names $key, which has no command in backend/cmd/"
  done
  return "$status"
}

# The four platforms of mise.toml: the laptops and the runners. The lock file
# is written anew: `terraform providers lock` keeps the version that a lock
# file holds, and fails when providers.hcl names another one. The versions in
# providers.hcl are exact, so the new file differs from the old one only where
# a version changed.
lock() {
  pins_root
  rm -f "$pins/.terraform.lock.hcl"
  terraform -chdir="$pins" providers lock \
    -platform=linux_amd64 -platform=linux_arm64 -platform=darwin_arm64 -platform=darwin_amd64
  cp "$pins/.terraform.lock.hcl" "$live/providers.lock.hcl"
}

require_environment() {
  [ -f "$live/${1:-}/env.hcl" ] || {
    echo "infra: name an environment: $(environments | tr '\n' ' ')" >&2
    exit 2
  }
}

# run_unit <mode> <environment> <unit> <Terraform command and its arguments>...
run_unit() {
  local mode="$1" environment="$2" unit="$3" status=0
  shift 3
  begin_run "$mode" "$environment"
  TG_DOWNLOAD_DIR="$PWD/.cache/terragrunt/$mode/$environment/.terragrunt-cache" \
    terragrunt run --log-level error --working-dir "$live/$environment/$unit" -- "$@" || status=$?
  end_run "$mode" "$environment" "$status"
}

# The Region of an environment, for the AWS CLI.
region_of() {
  sed -n -E 's/^  region += "(.*)"$/\1/p' "$live/$1/env.hcl"
}

# Steps 1, 2, and 4 of a deployment. Between them, `deploy` pushes the images
# and prepares the database.
apply_foundation() {
  local mode="$1" environment="$2" unit
  for unit in network database platform; do
    run_unit "$mode" "$environment" "$unit" apply -auto-approve -no-color
  done
}

# Runs the task of the unit `database` once in the cluster of the unit
# `platform`, waits until it stops, and fails unless its container exited
# with 0.
prepare_database() {
  local environment="$1" task cluster network arn code
  task=$(run_unit aws "$environment" database output -json db_task)
  cluster=$(run_unit aws "$environment" platform output -raw cluster_arn)
  network=$(jq -c '{awsvpcConfiguration: {subnets: .subnet_ids, securityGroups: [.security_group_id], assignPublicIp: "DISABLED"}}' <<< "$task")
  arn=$(aws ecs run-task --cluster "$cluster" --launch-type FARGATE \
    --task-definition "$(jq -r .task_definition_arn <<< "$task")" \
    --network-configuration "$network" --started-by infra.sh \
    --query 'tasks[0].taskArn' --output text)
  echo "infra: preparing the database: $arn"
  aws ecs wait tasks-stopped --cluster "$cluster" --tasks "$arn"
  code=$(aws ecs describe-tasks --cluster "$cluster" --tasks "$arn" \
    --query 'tasks[0].containers[0].exitCode' --output text)
  if [ "$code" != 0 ]; then
    # A task that never started its container, because the image or a secret
    # could not be read, has no exit code; ECS says why it stopped.
    aws ecs describe-tasks --cluster "$cluster" --tasks "$arn" \
      --query 'tasks[0].[stoppedReason, containers[0].reason]' --output text >&2
    echo "infra: the task that prepares the database failed (exit code $code); its output is in the log group /$environment/db" >&2
    exit 1
  fi
}

bootstrap() {
  local environment="$1"
  require_environment "$environment"
  fill_provider_cache
  TG_DOWNLOAD_DIR="$PWD/.cache/terragrunt/aws/$environment/.terragrunt-cache" \
    terragrunt backend bootstrap --log-level error --working-dir "$live/$environment/ci"
  # A person runs this, so Terraform shows its plan and asks before it
  # applies.
  TF_INPUT=1 TG_NON_INTERACTIVE=false run_unit aws "$environment" ci apply -no-color
}

plan() {
  local environment="$1"
  require_environment "$environment"
  fill_provider_cache
  run_all aws "$environment" plan -no-color -lock-timeout=300s
}

# How long step 5 waits at most: longer than the longest deployment of a
# service that can still succeed, counted from the apply of its unit, which
# comes before the step. Every service of the modules rolls out with the
# defaults of ECS (minimumHealthyPercent 100, maximumPercent 200), wants at
# most 6 tasks, and has the circuit breaker with its defaults
# (BOUNDED_PERCENT 50, resetOnHealthyTask): its threshold is 3, so a
# deployment that succeeds has had at most 2 failed tasks in a row before a
# healthy one. In seconds:
#   the start of a task on Fargate, its images pulled     120 (a guess:
#                                                             AWS gives none)
#   the container health check: startPeriod 30, then 3
#   retries 10 apart, each with a timeout of 3, so a task
#   is healthy, or unhealthy, by                           30 + 3 x 13 = 69
#   web: 2 healthy checks of the target group, 10 apart    20
#   the stop of a task: deregistration_delay 30 (web),
#   then stopTimeout 60                                    90
# A failed task 120 + 69 + 90 = 279, the healthy one 120 + 69 + 20 = 209, and
# the old tasks then stop in 90: 2 x 279 + 209 + 90 = 857, below 900. A task
# that fails to reach RUNNING is started again after a growing delay, up to
# 27 minutes (the throttle logic of ECS), which no limit here covers: the
# step then fails while ECS goes on. Raise the limit with startPeriod, the
# health checks, deregistration_delay, stopTimeout, or the threshold of the
# circuit breaker, and keep it within the timeout of the job
# (.github/workflows/deploy.yml).
steady_seconds=900

deploy() {
  local environment="$1" registry cluster since
  require_environment "$environment"
  if [ "$environment" = prd ] && [ "${GITHUB_ACTIONS:-}" != true ]; then
    echo "infra: prd is deployed by the workflow, after a person approved the job (TPL-0018); run \`make infra-plan ENV=prd\` to see what it would change" >&2
    exit 1
  fi
  AWS_REGION=$(region_of "$environment")
  export AWS_REGION
  fill_provider_cache

  run_unit aws "$environment" registry apply -auto-approve -no-color
  registry=$(run_unit aws "$environment" registry output -json repository_urls | jq -r '[.[]][0] | split("/")[0]')
  tools/scripts/images.sh push "$registry"

  apply_foundation aws "$environment"
  prepare_database "$environment"
  cluster=$(run_unit aws "$environment" platform output -raw cluster_arn)
  # The service deployments that the apply starts are those created after
  # this time. A minute earlier, so that a clock of this machine that is
  # ahead of AWS by less than that still finds them; steps 1 to 3 start no
  # service deployment, so none of the minute before belongs to another run.
  since=$(($(date +%s) - 60))
  run_all aws "$environment" apply -no-color -lock-timeout=300s
  tools/scripts/infra-steady.sh wait "$cluster" "$since" "$steady_seconds"
}

domain_of() {
  sed -n -E 's/^  domain_name += "(.*)"$/\1/p' "$live/$1/env.hcl"
}

# Whether the env.hcl of an environment names working hours (TPL-0034): an
# object, where an environment without them has null.
has_working_hours() {
  grep -Eq '^  working_hours += \{' "$live/$1/env.hcl"
}

# hours start|stop <environment>: what the start or the end of the working
# hours does to the services, at another time (tools/scripts/infra-hours.sh),
# then the wait of step 5 of a deployment. The next scheduled action changes
# the services again. An environment without working hours has no count to
# go back to, and its services never stop.
hours() {
  local action="$1" environment="$2" cluster since
  require_environment "$environment"
  if ! has_working_hours "$environment"; then
    echo "infra: $environment names no working hours in env.hcl: its services run all the time, and no schedule says how many tasks to $action (TPL-0034)" >&2
    exit 1
  fi
  AWS_REGION=$(region_of "$environment")
  export AWS_REGION
  fill_provider_cache
  cluster=$(run_unit aws "$environment" platform output -raw cluster_arn)
  since=$(($(date +%s) - 60))
  tools/scripts/infra-hours.sh "$action" "$cluster"
  tools/scripts/infra-steady.sh wait "$cluster" "$since" "$steady_seconds"
}

# How long the smoke test waits at most for the record of the sending of the
# mails, once its scenarios passed: longer than a mail takes from the change
# that causes it to its line in CloudWatch Logs, with one failed handling of
# its event. In seconds:
#   the relay of the outbox reads it every second         1
#   EventBridge puts the event into the queue              a few (a guess:
#                                                          AWS gives none)
#   the worker polls the queue, and gets a message as
#   soon as one is there                                   0
#   the handling of the message, the mail included, at
#   most (HandleTimeout of the worker)                     25
#   a handling that fails: the message comes again after
#   the visibility timeout of the queue, and is handled
#   again                                                  60 + 25
#   the log driver sends the line every 5 seconds, and
#   CloudWatch Logs makes it searchable                    5 + 30 (a guess:
#                                                          AWS gives none)
# 1 + 25 + 60 + 25 + 35 = 146 and a few, below 180. The first mail of a
# scenario is due long before its end. Raise the limit with the visibility
# timeout or HandleTimeout.
mail_seconds=180

# The smoke test never runs against prd, whoever asks.
refuse_smoke_of_prd() {
  if [ "$1" = prd ]; then
    echo "infra: the smoke test makes a user, and its scenarios make what a person makes, in the environment that it tests, so it never runs against prd (TPL-0035)" >&2
    exit 1
  fi
}

# What the smoke test must know of an environment, from the outputs of its
# units: the address of the site, the id of the user pool, and the log group
# of each context, as a JSON object from the name of the context to the name
# of the group. Reading them needs the state, so the role that deploys reads
# them, and hands them to the role of the smoke test, which cannot.
read_smoke_inputs() {
  local environment="$1" unit context group
  fill_provider_cache
  smoke_site=$(run_unit aws "$environment" web output -raw url)
  smoke_pool=$(run_unit aws "$environment" identity output -raw user_pool_id)
  smoke_groups='{}'
  for unit in "$live/$environment"/contexts/*/terragrunt.hcl; do
    [ -f "$unit" ] || continue
    context=$(basename "$(dirname "$unit")")
    group=$(run_unit aws "$environment" "contexts/$context" output -raw log_group_name)
    smoke_groups=$(jq -c --arg context "$context" --arg group "$group" '. + {($context): $group}' <<< "$smoke_groups")
  done
}

# smoke-inputs <environment>: prints what the smoke test must know of the
# environment, a line `name=value` each, in the names that `smoke` reads from
# its environment in upper case with SMOKE_ before them. In a job of GitHub
# Actions the lines also become outputs of the step (GITHUB_OUTPUT), which
# the job of the deployment hands to the job of the smoke test. None of them
# is a secret.
smoke_inputs() {
  local environment="$1"
  require_environment "$environment"
  refuse_smoke_of_prd "$environment"
  AWS_REGION=$(region_of "$environment")
  export AWS_REGION
  read_smoke_inputs "$environment"
  printf 'site=%s\nuser_pool=%s\nlog_groups=%s\n' "$smoke_site" "$smoke_pool" "$smoke_groups" \
    | tee -a "${GITHUB_OUTPUT:-/dev/null}"
}

# smoke <environment>: the smoke test after a deployment (TPL-0035). With
# SMOKE_SITE, SMOKE_USER_POOL, and SMOKE_LOG_GROUPS in the environment, as
# `smoke-inputs` printed them, it reads no state and needs no Terraform: the
# job of the smoke test runs so, as a role that may do what the test does
# and nothing else. Without them it reads them itself, for a person who runs
# the test by hand with a role that reads the state.
smoke() {
  local environment="$1" since context group
  require_environment "$environment"
  refuse_smoke_of_prd "$environment"
  AWS_REGION=$(region_of "$environment")
  export AWS_REGION
  if [ -n "${SMOKE_SITE:-}${SMOKE_USER_POOL:-}${SMOKE_LOG_GROUPS:-}" ]; then
    smoke_site=${SMOKE_SITE:-} smoke_pool=${SMOKE_USER_POOL:-} smoke_groups=${SMOKE_LOG_GROUPS:-}
    # All three or none: a job that lost one must not fall back to the state.
    if [ -z "$smoke_site" ] || [ -z "$smoke_pool" ] || ! jq -e 'type == "object"' > /dev/null 2>&1 <<< "$smoke_groups"; then
      echo "infra: SMOKE_SITE, SMOKE_USER_POOL, and SMOKE_LOG_GROUPS (a JSON object) come together, as \`make smoke-inputs ENV=$environment\` prints them; unset all three to read them from the state" >&2
      exit 2
    fi
  else
    read_smoke_inputs "$environment"
  fi
  smoke_records=$(mktemp)
  trap 'rm -f "$smoke_records"' EXIT
  # A minute earlier, so that a clock of this machine that is ahead of AWS
  # by less than that still finds the lines.
  since=$(($(date +%s) - 60))
  tools/scripts/smoke-deployed.sh scenario "$environment" "$smoke_site" "$smoke_pool" "$smoke_records" "$PWD/.cache/playwright/smoke"
  for context in $(jq -r '.context' "$smoke_records" | sort -u); do
    group=$(jq -r --arg context "$context" '.[$context] // empty' <<< "$smoke_groups")
    if [ -z "$group" ]; then
      echo "infra: a scenario expects a mail of the context $context, and $environment has no log group of that name among $smoke_groups: the unit contexts/$context is missing, or the inputs are those of another deployment" >&2
      exit 1
    fi
    tools/scripts/smoke-deployed.sh wait "$context" "$group" "$since" "$mail_seconds" "$smoke_records"
  done
}

# What an account holds before its first deployment exists in the emulator
# only if the rehearsal puts it there. The hosted zone of the domain name of
# stg, once for the life of the emulator; the unit `web` takes its ID in
# place of the one in env.hcl (infra/live/_units/web.hcl).
emulator_hosted_zone() {
  local domain id
  domain=$(domain_of stg)
  id=$(aws route53 list-hosted-zones-by-name --dns-name "$domain." \
    --query "HostedZones[?Name=='$domain.'].Id | [0]" --output text)
  if [ -z "$id" ] || [ "$id" = None ]; then
    id=$(aws route53 create-hosted-zone --name "$domain" --caller-reference "rehearsal-$(date +%s)" \
      --query HostedZone.Id --output text)
  fi
  printf '%s\n' "${id##*/}"
}

# The emulator never issues a certificate, so the unit `web` could wait for
# one forever. The rehearsal requests a certificate for the domain name of
# stg itself, once for the life of the emulator, and the unit takes its ARN.
# The load balancer of the emulator accepts a certificate that is not issued.
emulator_certificate() {
  local region domain arn
  region=$(region_of stg)
  domain=$(domain_of stg)
  arn=$(aws acm list-certificates --region "$region" \
    --query "CertificateSummaryList[?DomainName=='$domain'].CertificateArn | [0]" --output text)
  if [ -z "$arn" ] || [ "$arn" = None ]; then
    arn=$(aws acm request-certificate --region "$region" --domain-name "$domain" \
      --validation-method DNS --query CertificateArn --output text)
  fi
  printf '%s\n' "$arn"
}

# verify_rules <directory for its files>: the rules of the security groups of
# the tasks of stg, as the units applied them. Those on port 8080 against the
# lists of infra/callers/ (tools/scripts/infra-callers.sh), and those that
# name an address outside the VPC, where the network has a NAT gateway
# (tools/scripts/infra-egress.sh). The emulator keeps the rules and enforces
# none: this proves which rules the units create, not that a task reaches an
# API or the internet, or is refused.
verify_rules() {
  local region names file ids
  region=$(region_of stg)
  names=stg-services
  for file in infra/callers/*.gen.json; do
    names="$names,stg-$(basename "$file" .gen.json)"
  done
  aws ec2 describe-security-groups --region "$region" --filters "Name=group-name,Values=$names" \
    --query 'SecurityGroups[].[GroupId,GroupName]' --output text > "$1/groups"
  ids=$(cut -f 1 "$1/groups" | paste -s -d , -)
  : > "$1/rules"
  if [ -n "$ids" ]; then
    aws ec2 describe-security-group-rules --region "$region" --filters "Name=group-id,Values=$ids" \
      --output json | jq -r '.SecurityGroupRules[] | [.GroupId,
        (if .IsEgress then "egress" else "ingress" end), .IpProtocol,
        (.FromPort | tostring), (.ToPort | tostring), .ReferencedGroupInfo.GroupId // "-",
        .CidrIpv4 // "-", .CidrIpv6 // "-", .PrefixListId // "-",
        ([.Tags // [] | .[] | select(.Key == "Unit") | .Value] | first // "-")] | @tsv' > "$1/rules"
  fi
  local status=0
  tools/scripts/infra-callers.sh "$live/stg" "$1/groups" "$1/rules" || status=1
  tools/scripts/infra-egress.sh "$live/stg" "$1/groups" "$1/rules" || status=1
  return "$status"
}

# verify_tasks <directory for its files>: the task definitions that the
# services of stg run, and those that the schedules of its jobs of the way
# task start (TPL-0036), as the units registered them, each container on a
# line for tools/scripts/infra-collector.sh. The emulator keeps them and runs
# no task: this proves what the units register, not that a collector starts.
verify_tasks() {
  local region cluster=stg definition group name
  region=$(region_of stg)
  {
    # describe-services takes ten services at a time.
    aws ecs list-services --region "$region" --cluster "$cluster" --output json \
      | jq -r '.serviceArns[]' \
      | xargs -r -n 10 aws ecs describe-services --region "$region" --cluster "$cluster" --output json --services \
      | jq -r '.services[].taskDefinition'
    # Scheduler of AWS Emulator lists the schedules of every region, those of
    # the local system included: those of the region alone.
    aws scheduler list-schedules --region "$region" --output json \
      | jq -r --arg region "$region" '.Schedules[] | select(.Arn | contains(":scheduler:" + $region + ":"))
        | [.GroupName, .Name] | @tsv' \
      | while IFS="$(printf '\t')" read -r group name; do
        aws scheduler get-schedule --region "$region" --group-name "$group" --name "$name" --output json \
          | jq -r '.Target.EcsParameters.TaskDefinitionArn // empty'
      done
  } | while IFS= read -r definition; do
    aws ecs describe-task-definition --region "$region" --task-definition "$definition" --include TAGS --output json \
      | jq -r '([.tags // [] | .[] | select(.key == "Unit") | .value] | first // "-") as $unit
          | .taskDefinition.family as $family
          | .taskDefinition.containerDefinitions[]
          | [$family, $unit, .name, .image, (if .essential == false then "false" else "true" end),
            ([.environment // [] | .[] | select(.name == "OTEL_EXPORTER_OTLP_ENDPOINT") | .value] | first // "-"),
            ([.dependsOn // [] | .[] | select(.containerName == "collector") | .condition] | first // "-")]
          | @tsv'
  done > "$1/containers"
  tools/scripts/infra-collector.sh "$live/stg" "$1/containers"
}

# verify_alarms <directory for its files>: the alarms of stg, as the unit
# monitoring applied them, beside what they watch, as facts for
# tools/scripts/infra-alarms.sh: the services of the cluster, the dead-letter
# queues, the target of every rule of every bus with its dead-letter queue,
# its retry policy, and the statements of the policy of that queue, the topic
# of the alarms with the statements of its policy and of that of its key, the
# rules of the default bus that send a failed deployment, and those that send
# a task of a job that failed (TPL-0036). A rule that AWS
# manages, such as Events-Archive-contexts of the archive of the bus, is left
# out: nobody sets its target. The emulator keeps the alarms and evaluates
# none: this proves what the units create, not that an alarm fires or that a
# mail arrives.
# policy_allows <topic|key>: the statements of the policy on stdin that allow
# a service of AWS, one action a line, as facts for infra-alarms.sh.
policy_allows() {
  jq -r --arg policy "$1" '[.Statement // []] | flatten | .[] | select(.Effect == "Allow")
    | ([.Principal | objects | .Service // empty] | flatten | .[]) as $principal
    | ([.Action] | flatten | .[]) as $action
    | [$policy, $principal, $action] | "allow\t" + join("\t")'
}

verify_alarms() {
  local region cluster=stg url bus rule topic key queue
  region=$(region_of stg)
  {
    aws ecs list-services --region "$region" --cluster "$cluster" --output json \
      | jq -r '.serviceArns[] | "service\t" + (split("/") | last)'
    aws sqs list-queues --region "$region" --output json | jq -r '.QueueUrls // [] | .[]' \
      | while IFS= read -r url; do
        aws sqs get-queue-attributes --region "$region" --queue-url "$url" --attribute-names RedrivePolicy --output json \
          | jq -r '.Attributes.RedrivePolicy // empty | fromjson | "dead-letter\t" + (.deadLetterTargetArn | split(":") | last)'
      done
    aws events list-event-buses --region "$region" --output json | jq -r '.EventBuses[].Name' \
      | while IFS= read -r bus; do
        # A rule that AWS manages, such as the one of the archive of the bus,
        # is not ours to watch.
        aws events list-rules --region "$region" --event-bus-name "$bus" --output json \
          | jq -r '.Rules[] | select(.ManagedBy == null) | .Name' \
          | while IFS= read -r rule; do
            aws events list-targets-by-rule --region "$region" --event-bus-name "$bus" --rule "$rule" --output json \
              | jq -r --arg bus "$bus" --arg rule "$rule" '.Targets[]
                | ["target", $bus, $rule, .Arn, (.DeadLetterConfig.Arn // "-"),
                  (if .RetryPolicy then "\(.RetryPolicy.MaximumEventAgeInSeconds // "-")/\(.RetryPolicy.MaximumRetryAttempts // "-")" else "-" end)]
                | @tsv'
          done
      done > "$1/targets"
    cat "$1/targets"
    # The policy of the dead-letter queue of each target, by the name of the
    # queue.
    cut -f 5 "$1/targets" | { grep -v '^-$' || true; } | sed 's/.*://' | sort -u \
      | while IFS= read -r queue; do
        url=$(aws sqs get-queue-url --region "$region" --queue-name "$queue" --query QueueUrl --output text) || continue
        aws sqs get-queue-attributes --region "$region" --queue-url "$url" --attribute-names Policy --output json \
          | jq -r '.Attributes.Policy // "{\"Statement\": []}"' | policy_allows "queue:$queue"
      done
    topic=$(aws sns list-topics --region "$region" --output json \
      | jq -r --arg name "$cluster-alarms" '[.Topics[].TopicArn | select(endswith(":" + $name))] | first // empty')
    if [ -n "$topic" ]; then
      aws sns get-topic-attributes --region "$region" --topic-arn "$topic" --output json > "$1/topic"
      key=$(jq -r '.Attributes.KmsMasterKeyId // empty' "$1/topic")
      printf 'topic\t%s\t%s\n' "$topic" "${key:--}"
      jq -r '.Attributes.Policy // "{\"Statement\": []}" | fromjson' "$1/topic" | policy_allows topic
      if [ -n "$key" ]; then
        aws kms get-key-policy --region "$region" --key-id "$key" --policy-name default --query Policy --output text \
          | policy_allows key
      fi
    fi
    aws cloudwatch describe-alarms --region "$region" --alarm-name-prefix "$cluster-" --output json \
      | jq -r '.MetricAlarms[] | .AlarmName as $name
        | ("alarm\t" + $name + "\t" + ((.AlarmActions // []) | join(",") | if . == "" then "-" else . end)
          + "\t" + ((.OKActions // []) | join(",") | if . == "" then "-" else . end)),
          ((.Dimensions // []) + [(.Metrics // [])[] | .MetricStat.Metric.Dimensions // [] | .[]]
            | .[] | "watches\t" + $name + "\t" + .Name + "=" + .Value)'
    # The schedules of the jobs (TPL-0036), with what Scheduler does with an
    # invocation that it cannot hand over. Those of the region alone:
    # Scheduler of AWS Emulator lists the schedules of every region, those of
    # the local system included.
    aws scheduler list-schedules --region "$region" --output json \
      | jq -r --arg region "$region" '.Schedules[] | select(.Arn | contains(":scheduler:" + $region + ":"))
        | [.GroupName, .Name] | @tsv' \
      | while IFS="$(printf '\t')" read -r group name; do
        aws scheduler get-schedule --region "$region" --group-name "$group" --name "$name" --output json \
          | jq -r '["schedule", .GroupName, .Name, .Target.Arn, (.Target.DeadLetterConfig.Arn // "-"),
              (if .Target.RetryPolicy then "\(.Target.RetryPolicy.MaximumEventAgeInSeconds // "-")/\(.Target.RetryPolicy.MaximumRetryAttempts // "-")" else "-" end)]
            | @tsv'
      done
    aws events list-rules --region "$region" --event-bus-name default --output json \
      | jq -r '.Rules[] | select((.EventPattern // "") | contains("SERVICE_DEPLOYMENT_FAILED")) | .Name' \
      | while IFS= read -r rule; do
        aws events list-targets-by-rule --region "$region" --event-bus-name default --rule "$rule" --output json \
          | jq -r --arg rule "$rule" '.Targets[] | "deployment\t" + $rule + "\t" + .Arn'
      done
    aws events list-rules --region "$region" --event-bus-name default --output json \
      | jq -r '.Rules[] | select((.EventPattern // "") | contains("ECS Task State Change")) | .Name' \
      | while IFS= read -r rule; do
        aws events list-targets-by-rule --region "$region" --event-bus-name default --rule "$rule" --output json \
          | jq -r --arg rule "$rule" '.Targets[] | "job-failure\t" + $rule + "\t" + .Arn'
      done
  } > "$1/facts"
  tools/scripts/infra-alarms.sh "$live/stg" "$1/facts"
}

# verify_hours <directory for its files>: the scheduled actions of the
# working hours of stg (TPL-0034), as the units applied them, beside the
# services of the cluster, for tools/scripts/infra-hours.sh. The emulator
# keeps the actions: this proves what the units create, not that an action
# runs at its time.
verify_hours() {
  local region cluster=stg
  region=$(region_of stg)
  aws ecs list-services --region "$region" --cluster "$cluster" --output json \
    | jq -r '.serviceArns[] | split("/") | last' > "$1/services"
  aws application-autoscaling describe-scheduled-actions --region "$region" --service-namespace ecs \
    --output json > "$1/actions"
  tools/scripts/infra-hours.sh verify "$live/stg" "$1/services" "$1/actions"
}

rehearse() {
  local log environment work
  # The endpoint of every AWS service, the CA of the emulator, and
  # placeholder credentials. root.hcl refuses an endpoint that is not on this
  # machine, and no credentials of a real account stay in the environment.
  unset AWS_PROFILE AWS_SESSION_TOKEN AWS_ROLE_ARN AWS_WEB_IDENTITY_TOKEN_FILE
  eval "$(tools/scripts/aws.sh env)"
  export INFRA_EMULATOR=1
  # The emulator keeps the state in its S3, so the state lives exactly as
  # long as the resources that it describes; the bucket is created on the
  # first run after a start.
  export TG_BACKEND_BOOTSTRAP=true
  fill_provider_cache
  INFRA_EMULATOR_CERTIFICATE_ARN=$(emulator_certificate)
  INFRA_EMULATOR_HOSTED_ZONE_ID=$(emulator_hosted_zone)
  export INFRA_EMULATOR_CERTIFICATE_ARN INFRA_EMULATOR_HOSTED_ZONE_ID

  log=$(mktemp)
  if ! {
    run_unit emulator stg registry apply -auto-approve -no-color \
      && apply_foundation emulator stg \
      && run_all emulator stg apply -no-color -lock-timeout=300s
  } > "$log" 2>&1; then
    grep -E 'ERROR|STDERR|Error' "$log" | findings 'terragrunt apply' stg
    rm -f "$log"
    echo "infra: stg does not apply to AWS Emulator" >&2
    exit 1
  fi
  work=$(mktemp -d)
  if ! verify_rules "$work"; then
    rm -rf "$log" "$work"
    echo "infra: the security groups of the tasks of stg do not hold the calls of infra/callers/, or let a task reach what TPL-0030 does not allow outside the VPC" >&2
    exit 1
  fi
  if ! verify_tasks "$work"; then
    rm -rf "$log" "$work"
    echo "infra: a task definition of stg runs no collector of OpenTelemetry, or a process that does not send to it (TPL-0035)" >&2
    exit 1
  fi
  if ! verify_alarms "$work"; then
    rm -rf "$log" "$work"
    echo "infra: a service, a dead-letter queue, or a rule of stg has no alarm, the target of a rule keeps nothing that it cannot deliver, or an alarm or a failed deployment cannot reach the topic of the alarms (TPL-0035)" >&2
    exit 1
  fi
  if ! verify_hours "$work"; then
    rm -rf "$log" "$work"
    echo "infra: a service of stg does not stop at the end of its working hours or start at their start (TPL-0034)" >&2
    exit 1
  fi
  rm -rf "$work"
  for environment in $(environments); do
    [ "$environment" != stg ] || continue
    if ! run_all emulator "$environment" plan -no-color -lock=false > "$log" 2>&1; then
      grep -E 'ERROR|STDERR|Error' "$log" | findings 'terragrunt plan' "$environment"
      rm -f "$log"
      echo "infra: $environment does not plan against AWS Emulator" >&2
      exit 1
    fi
  done
  rm -f "$log"
}

case "${1:-}" in
  lint)
    lint
    ;;
  validate)
    validate
    ;;
  rehearse)
    rehearse
    ;;
  lock)
    lock
    ;;
  bootstrap)
    bootstrap "${2:-}"
    ;;
  plan)
    plan "${2:-}"
    ;;
  deploy)
    deploy "${2:-}"
    ;;
  start | stop)
    hours "$1" "${2:-}"
    ;;
  smoke-inputs)
    smoke_inputs "${2:-}"
    ;;
  smoke)
    smoke "${2:-}"
    ;;
  *)
    echo "usage: infra.sh lint|validate|rehearse|lock|bootstrap <env>|plan <env>|deploy <env>|start <env>|stop <env>|smoke-inputs <env>|smoke <env>" >&2
    exit 2
    ;;
esac
