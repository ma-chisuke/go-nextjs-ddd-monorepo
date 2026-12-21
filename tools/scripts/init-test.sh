#!/usr/bin/env bash
# The test of `make init` (TPL-0026): what init leaves of the template must be
# a repository whose checks pass, with the samples and without them. The
# starter files of tools/init/starter/ are checked here alone: no check of the
# template reads them.
#
# init runs on copies of HEAD, each a Git repository of its own outside this
# checkout (tools/scripts/copy.sh).
#
# `init-test.sh` (make test-init) makes two copies:
#   1. without the samples: init -module github.com/example/shop -name shop,
#      then its result is committed, its READMEs and ARCHITECTURE name no
#      sample (samples_named), `make check` passes in it, and a second run of
#      init changes nothing;
#   2. with the samples: init -keep-samples, then the samples are still
#      there, and the checks that new names can break pass in it: the
#      generated code, the build and the tests of the Go code, the rules of
#      the architecture, and the types of the frontend. The other checks read
#      what the template's own `make check` reads, under other names, and a
#      second run of them in `make check-all` cost a hosted runner more time
#      than its linter of Go allows.
# The checks of the two copies run at the same time. When init fails in a
# copy, no check runs.
#
# `init-test.sh all` (make test-init-all) makes the first copy alone, and runs
# `make check-all` in it instead: the local system starts there, the images
# build, the infrastructure is rehearsed, and the evaluation proves its bare
# arm. The copy runs its own Docker Compose project, named after the project,
# on ports of its own, so that a local system of this checkout keeps running;
# the containers, the volumes, and the images of that project are removed at
# the end. The project is therefore named init-test-all here, a name that no
# other project on the machine has, and the test starts nothing when a
# Compose project of that name exists already. The copy shares the big caches
# of this checkout: the providers of Terraform and the databases of Trivy.
#
# In a repository that init initialized without the samples, only the second
# run of init is left to prove, in both modes.
#
# Each finding is one line, `<file>:<line>: [init/<rule>] <message>`, followed
# by what failed in the copy. The copies are removed at the end. With
# VERBOSE=1, the output of the checks in the copy is printed when they pass,
# too.
#
# Usage: init-test.sh [all]   (from the root of the repository)
set -uo pipefail

mode="${1:-check}"
case "$mode" in
  check | all) ;;
  *)
    echo "usage: init-test.sh [all]" >&2
    exit 2
    ;;
esac
verbose="${VERBOSE:-0}"

# Nothing from the calling make or the scope of a check may reach the copies:
# their checks look at every file, with no time budget, as in a new clone.
unset MAKEFLAGS MFLAGS MAKELEVEL MAKEOVERRIDES CHECK_SCOPE CHECK_FILES CHECK_BASE CHECK_STATE_DIR VERBOSE
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
# Nor anything that would point Docker Compose in the copy at the project of
# this checkout: the copy names its project in its own compose.yaml.
unset COMPOSE_PROJECT_NAME COMPOSE_FILE COMPOSE_PROFILES COMPOSE_ENV_FILES

cd "$(git rev-parse --show-toplevel)" || exit 2
repo=$PWD
make_cmd="${MAKE:-make}"
copy=tools/scripts/copy.sh
module=github.com/example/shop
name=shop
# `make check-all` in the copy starts a Docker Compose project and builds
# images under the name of the project, and the test removes them at the end:
# the name must be one that nothing else on the machine has.
if [ "$mode" = all ]; then
  name=init-test-all
fi
starters=tools/init/starter
# Paths that only the samples have, and the starter files: init removes them,
# and keeps them with -keep-samples.
samples=(backend/internal/facility backend/internal/notification backend/internal/reservation
  frontend/src/features/facility frontend/src/features/reservation "$starters")
# Paths that serve the repository of the template alone (TPL-0027): init
# removes them, with the samples and without them.
repository=(.claude/skills/triage-feedback .github/ISSUE_TEMPLATE/template-feedback.yml)
# What a project needs to send its feedback on the template, and to take its
# later versions: init keeps the guides, the skills, and the command, and
# writes the version of the template.
feedback=(.claude/skills/template-feedback/SKILL.md docs/guides/template-feedback.md .template-origin.toml
  .claude/skills/template-update/SKILL.md docs/guides/template-update.md tools/scripts/template-update.sh)

# The ports of the local system of the copy for `make check-all`, next to the
# defaults of compose.yaml, which a local system of this checkout may hold.
ports=(POSTGRES_PORT=25432 AWS_PORT=29297 MAILPIT_PORT=28025 OIDC_PORT=28090 FACILITY_PORT=28081 RESERVATION_PORT=28082 WEB_PORT=23000)
# The caches of this checkout that the copy uses as its own: the providers of
# Terraform (tools/scripts/terraform-init.sh) and the databases of Trivy for
# the images (make/security.mk). Hundreds of megabytes each, which the copy
# would download again.
caches=(.cache/terraform/plugins .cache/trivy-images)

work_tmp=$(mktemp -d "${TMPDIR:-/tmp}/init-test.XXXXXX") || exit 2
work=$(cd "$work_tmp" && pwd -P) || exit 2
removed="$work/removed"
kept="$work/kept"
# The copy whose Compose project the end tears down, once it may have one.
system=""

cleanup() {
  if [ -n "$system" ]; then
    teardown "$system"
  fi
  rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
# mise gives the copies the pinned tools, as it does this checkout.
export MISE_TRUSTED_CONFIG_PATHS="${MISE_TRUSTED_CONFIG_PATHS:+$MISE_TRUSTED_CONFIG_PATHS:}$work"

status=0
finding() {
  printf '%s:%s: [init/%s] %s\n' "$1" "$2" "$3" "$4"
  status=1
}

# indent <file>: the file, as the detail of the finding before it.
indent() {
  sed 's/^/    /' "$1"
}

# prepare <dir>: a copy of HEAD, committed, with the dependencies linked. The
# commit is also the branch origin/main of the copy, as in a clone of a
# repository that was created from the template: the checks that compare a
# change with its base then see what init removed, as they do for the team
# that commits the result of init (tools/scripts/merge-base.sh).
prepare() {
  "$copy" files HEAD "$1" \
    && "$copy" commit "$1" init-test "The template at $(git rev-parse --short HEAD)" \
    && git -C "$1" update-ref refs/remotes/origin/main HEAD \
    && "$copy" link "$1"
}

# initialize <dir> <argument>...: init in the copy, which prints into
# <dir>.init. Its own findings name the file and the line already, and are
# printed as they are.
initialize() {
  local dir="$1"
  shift
  if "$work/init" -C "$dir" -module "$module" -name "$name" "$@" > "$dir.init" 2>&1; then
    return 0
  fi
  if grep -E '^[^ ]+:[0-9]+: \[init/' "$dir.init"; then
    status=1
  else
    finding tools/init/main.go 1 run "init $* fails in a copy of HEAD:"
    indent "$dir.init"
  fi
  return 1
}

# commit_all <dir>: the result of init as a commit, as the next steps of init
# say, so that a second run finds a clean working tree.
commit_all() {
  (cd "$1" && git add --all && git commit --quiet --message "chore: initialize from the template") > "$1.commit" 2>&1 || {
    finding tools/scripts/init-test.sh 1 commit "cannot commit what init changed in $1:"
    indent "$1.commit"
    return 1
  }
}

# checks <dir>: `make check` in the copy, into <dir>.check.
checks() {
  (cd "$1" && CHECK_BUDGET=0 "$make_cmd" --no-print-directory check) > "$1.check" 2>&1
}

# The checks that the names of a project can break: what is generated from a
# path of the module, what compiles with it, and what reads it.
checks_of_names=(gen-check-api gen-check-sqlc gen-check-api-ts test-go lint-arch lint-frontend-types)

# name_checks <dir>: those checks in the copy, into <dir>.check.
name_checks() {
  (cd "$1" && "$make_cmd" --no-print-directory "${checks_of_names[@]}") > "$1.check" 2>&1
}

# project_of <dir>: the name of the Compose project of a checkout, from its
# compose.yaml.
project_of() {
  sed -n 's/^name: *//p' "$1/compose.yaml"
}

# share <dir>: the caches of this checkout, linked into the copy. A cache that
# is missing here is made here first, so that what the copy downloads stays
# for the next run.
share() {
  local cache
  for cache in "${caches[@]}"; do
    mkdir -p "$repo/$cache" "$(dirname "$1/$cache")"
    ln -s "$repo/$cache" "$1/$cache"
  done
}

# all_checks <dir>: `make check-all` in the copy, into <dir>.check, on the
# ports of the copy.
all_checks() {
  (cd "$1" && env "${ports[@]}" "$make_cmd" --no-print-directory check-all) > "$1.check" 2>&1
}

# teardown <dir>: the containers, the volumes, and the images of the Compose
# project of the copy, which `make check-all` started and built. The project
# is not the one of this checkout (all_of_init checks that first).
teardown() {
  local dir="$1" project
  project=$(project_of "$dir")
  {
    (cd "$dir" && "$make_cmd" --no-print-directory down)
    (cd "$dir" && docker compose down --volumes --remove-orphans)
    if [ -n "$project" ]; then
      docker image ls --quiet --filter "reference=$project/*" | sort -u | xargs -r docker image rm --force
    fi
  } > "$dir.teardown" 2>&1
}

# failed <dir> <what> <which checks fail>: the finding for a copy whose
# checks fail, with the output of each check that failed.
failed() {
  finding tools/init/main.go 1 check "$3 in the repository that $2 leaves:"
  grep -v -E '^ok +' "$1.check" | sed 's/^/    /'
}

# passed <dir>: the output of the checks of a copy that passed, with VERBOSE=1.
passed() {
  if [ "$verbose" = 1 ]; then
    sed 's/^/    /' "$1.check"
  fi
}

# twice <dir>: init again in the copy changes nothing.
twice() {
  plant "$1" || return 0
  if initialize "$1" && ! grep -q '^Nothing to change' "$1.init"; then
    finding tools/init/main.go 1 twice "a run of init after init changes the repository again:"
    indent "$1.init"
  fi
}

# plant <dir>: what a project writes after init, at paths that the samples
# had: the units of a context of its own, and the page of a problem under a
# slug of a sample. The second run of init must leave them, as it leaves
# everything else.
planted=(infra/live/_units/contexts/planted.hcl infra/live/stg/contexts/planted/terragrunt.hcl
  infra/live/prd/contexts/planted/terragrunt.hcl docs/problems/cancellation-too-late.md)
plant() {
  local path
  for path in "${planted[@]}"; do
    [ ! -e "$1/$path" ] || continue
    mkdir -p "$(dirname "$1/$path")" && printf '# A file of the project.\n' > "$1/$path"
  done
  if [ -n "$(git -C "$1" status --porcelain)" ]; then
    (cd "$1" && git add --all && git commit --quiet --message "feat: add what a project adds") > "$1.commit" 2>&1 || {
      finding tools/scripts/init-test.sh 1 commit "cannot commit the files of a project in $1:"
      indent "$1.commit"
      return 1
    }
  fi
}

# samples_gone <dir>: init removed every path of the samples.
samples_gone() {
  local path
  for path in "${samples[@]}"; do
    [ ! -e "$1/$path" ] || finding "$path" 1 samples "init left $path, which belongs to the samples"
  done
}

# feedback_kept <dir>: init removed what serves the repository of the
# template alone, kept what a project sends its feedback with, and recorded
# the commit of the copy that it ran on, with its tree. A project that kept
# the samples holds the record of its own first run, whose version init
# leaves as it is: a run that removes the samples changes the tables alone.
feedback_kept() {
  local path commit tree version
  for path in "${repository[@]}"; do
    [ ! -e "$1/$path" ] || finding "$path" 1 feedback "init left $path, which serves the repository of the template alone"
  done
  for path in "${feedback[@]}"; do
    [ -e "$1/$path" ] || finding "$path" 1 feedback "init left no $path, which a project needs to send its feedback or to take a later version"
  done
  if git -C "$1" cat-file -e 'HEAD~1:.template-origin.toml' 2> /dev/null; then
    version='/^\[/ { table = 1 } !table { print }'
    [ "$(git -C "$1" show 'HEAD~1:.template-origin.toml' | awk "$version")" = "$(awk "$version" "$1/.template-origin.toml")" ] \
      || finding .template-origin.toml 1 feedback "init changed the version in the record of an earlier run"
    return
  fi
  commit=$(git -C "$1" rev-parse --verify --quiet 'HEAD~1^{commit}') || commit=none
  tree=$(git -C "$1" rev-parse --verify --quiet 'HEAD~1^{tree}') || tree=none
  grep -qx "commit = \"$commit\"" "$1/.template-origin.toml" 2> /dev/null \
    || finding .template-origin.toml 1 feedback "the file does not name the commit that init ran on, $commit"
  grep -qx "tree = \"$tree\"" "$1/.template-origin.toml" 2> /dev/null \
    || finding .template-origin.toml 1 feedback "the file does not name the tree of the commit that init ran on, $tree"
}

# samples_named <dir>: the READMEs and ARCHITECTURE of a copy without the
# samples name none of them, in English or in Japanese, outside the places
# that say where to read them: the section of the README on the template, and
# the sentence at the top of ARCHITECTURE that says what make init does with
# them. These four files alone, because they describe the repository as a
# whole and a team reads them first. A guide may name a sample as its model,
# as it says near its top; a decision record of the template and a test of a
# tool may name the samples, because both belong to the template.
samples_named() {
  local file line word
  for file in README.md README.ja.md ARCHITECTURE.md ARCHITECTURE.ja.md; do
    [ -f "$1/$file" ] || continue
    while IFS=$'\t' read -r line word; do
      finding "$file" "$line" samples-named "names the samples, which init removed: \"$word\". Put it in a region of the template, or say it without the samples."
    done < <(awk -v architecture="${file%%.*}" '
      NR == 1 { intro = 1 }
      /^## / { intro = 0; template = ($0 == "## Created from a template" || $0 == "## テンプレートから作ったリポジトリ") }
      template || (architecture == "ARCHITECTURE" && intro && /make init/) { next }
      match(tolower($0), /(^|[^a-z])(facility|facilities|reservations?|notifications?|rooms?|book|books|booked|booking|bookings)([^a-z]|$)/) {
        word = substr($0, RSTART, RLENGTH)
        gsub(/^[^A-Za-z]+|[^A-Za-z]+$/, "", word)
        print NR "\t" word
        next
      }
      match($0, /施設|予約|通知|部屋/) { print NR "\t" substr($0, RSTART, RLENGTH) }
    ' "$1/$file")
  done
}

# check_of_init: `make check` in the copy without the samples, and the checks
# of the names in the copy with them, at the same time.
check_of_init() {
  local path kept_checks
  if ! { initialize "$removed" && commit_all "$removed" && initialize "$kept" -keep-samples && commit_all "$kept"; }; then
    exit 1
  fi
  samples_gone "$removed"
  samples_named "$removed"
  feedback_kept "$removed"
  feedback_kept "$kept"
  for path in "${samples[@]}"; do
    [ -e "$kept/$path" ] || finding "$path" 1 keep-samples "init -keep-samples removed $path"
  done

  name_checks "$kept" &
  kept_checks=$!
  if checks "$removed"; then passed "$removed"; else failed "$removed" "init without the samples" "make check fails"; fi
  if wait "$kept_checks"; then passed "$kept"; else failed "$kept" "init -keep-samples" "make ${checks_of_names[*]} fails"; fi
}

# all_of_init: `make check-all` in the copy without the samples.
all_of_init() {
  local project projects
  if ! { initialize "$removed" && commit_all "$removed"; }; then
    exit 1
  fi
  samples_gone "$removed"
  samples_named "$removed"
  feedback_kept "$removed"
  project=$(project_of "$removed")
  if [ "$project" != "$name" ]; then
    finding compose.yaml 1 project "the copy would run the Compose project \"$project\"; init must give it the name $name"
    exit 1
  fi
  # The end of the test removes the project by its name, so the test must be
  # the one that started it.
  if ! projects=$(docker compose ls --all --quiet 2>&1); then
    finding tools/scripts/init-test.sh 1 docker "cannot list the Docker Compose projects: $projects"
    exit 1
  fi
  if grep -Fxq "$project" <<< "$projects"; then
    finding compose.yaml 1 project "a Docker Compose project $project exists already: another run of this test holds it, or a run that was killed left it. Remove it with: docker compose --project-name $project down --volumes"
    exit 1
  fi
  share "$removed"
  system=$removed
  if all_checks "$removed"; then passed "$removed"; else failed "$removed" "init without the samples" "make check-all fails"; fi
}

# prepare_all <dir>...: the copies of the mode.
prepare_all() {
  local dir
  for dir in "$@"; do
    prepare "$dir" || return 1
  done
}

copies=("$removed")
if [ "$mode" = check ]; then
  copies+=("$kept")
fi
if ! prepare_all "${copies[@]}" > "$work/prepare.log" 2>&1; then
  finding tools/scripts/copy.sh 1 copy "cannot make a copy of HEAD:"
  indent "$work/prepare.log"
  exit 1
fi
# init as HEAD has it, built once from a copy.
if ! (cd "$removed/tools" && go build -o "$work/init" ./init) > "$work/build.log" 2>&1; then
  finding tools/init/main.go 1 build "init does not build:"
  indent "$work/build.log"
  exit 1
fi

# A repository that init has initialized without the samples holds no
# starter files any more, and init has nothing left to do in it.
if [ ! -d "$removed/$starters" ]; then
  twice "$removed"
elif [ "$mode" = all ]; then
  all_of_init
  twice "$removed"
else
  check_of_init
  twice "$removed"
fi
# The script fails when it printed a finding.
[ "$status" -eq 0 ]
