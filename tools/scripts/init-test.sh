#!/usr/bin/env bash
# The test of `make init` (TPL-0026): what init leaves of the template must be
# a repository whose checks pass, with the samples and without them. The
# starter files of tools/init/starter/ are checked here alone: no check of the
# template reads them.
#
# init runs on two copies of HEAD, each a Git repository of its own outside
# this checkout (tools/scripts/copy.sh):
#   1. without the samples: init -module github.com/example/shop -name shop,
#      then its result is committed, `make check` passes in it, and a second
#      run of init changes nothing;
#   2. with the samples: init -keep-samples, then the samples are still
#      there, and the checks that new names can break pass in it: the
#      generated code, the build and the tests of the Go code, the rules of
#      the architecture, and the types of the frontend. The other checks read
#      what the template's own `make check` reads, under other names, and a
#      second run of them in `make check-all` cost a hosted runner more time
#      than its linter of Go allows.
# The checks of the two copies run at the same time. When init fails in a
# copy, no check runs. In a repository that init initialized without the
# samples, only the second run is left to prove.
#
# Each finding is one line, `<file>:<line>: [init/<rule>] <message>`, followed
# by what failed in the copy. The copies are removed at the end.
#
# Usage: init-test.sh   (from the root of the repository)
set -uo pipefail

# Nothing from the calling make or the scope of a check may reach the copies:
# their checks look at every file, with no time budget, as in a new clone.
unset MAKEFLAGS MFLAGS MAKELEVEL MAKEOVERRIDES CHECK_SCOPE CHECK_FILES CHECK_BASE CHECK_STATE_DIR VERBOSE
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX

cd "$(git rev-parse --show-toplevel)" || exit 2
make_cmd="${MAKE:-make}"
copy=tools/scripts/copy.sh
module=github.com/example/shop
name=shop
starters=tools/init/starter
# Paths that only the samples have, and the starter files: init removes them,
# and keeps them with -keep-samples.
samples=(backend/internal/facility backend/internal/notification backend/internal/reservation
  frontend/src/features/facility frontend/src/features/reservation "$starters")

work_tmp=$(mktemp -d "${TMPDIR:-/tmp}/init-test.XXXXXX") || exit 2
work=$(cd "$work_tmp" && pwd -P) || exit 2
trap 'rm -rf "$work"' EXIT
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

# failed <dir> <what> <which checks fail>: the finding for a copy whose
# checks fail, with the output of each check that failed.
failed() {
  finding tools/init/main.go 1 check "$3 in the repository that $2 leaves:"
  grep -v -E '^ok +' "$1.check" | sed 's/^/    /'
}

removed="$work/removed"
kept="$work/kept"
if ! { prepare "$removed" && prepare "$kept"; } > "$work/prepare.log" 2>&1; then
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

# twice <dir>: init again in the copy changes nothing.
twice() {
  if initialize "$1" && ! grep -q '^Nothing to change' "$1.init"; then
    finding tools/init/main.go 1 twice "a run of init after init changes the repository again:"
    indent "$1.init"
  fi
}

# A repository that init has initialized without the samples holds no
# starter files any more, and init has nothing left to do in it.
if [ ! -d "$removed/$starters" ]; then
  twice "$removed"
  exit "$status"
fi

if ! { initialize "$removed" && commit_all "$removed" && initialize "$kept" -keep-samples && commit_all "$kept"; }; then
  exit 1
fi
for path in "${samples[@]}"; do
  [ ! -e "$removed/$path" ] || finding "$path" 1 samples "init left $path, which belongs to the samples"
  [ -e "$kept/$path" ] || finding "$path" 1 keep-samples "init -keep-samples removed $path"
done

name_checks "$kept" &
kept_checks=$!
checks "$removed" || failed "$removed" "init without the samples" "make check fails"
wait "$kept_checks" || failed "$kept" "init -keep-samples" "make ${checks_of_names[*]} fails"

twice "$removed"
exit "$status"
