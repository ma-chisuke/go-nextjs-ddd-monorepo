#!/usr/bin/env bash
# Make a copy of this repository outside the checkout: the files of a commit,
# in a Git repository of their own, with the dependencies of this checkout
# linked in. The evaluation (evals/run.sh) and the test of init
# (tools/scripts/init-test.sh) work in such copies, so nothing that runs there
# can touch this checkout, and its parent directories hold no file of it.
#
# Usage: copy.sh files <ref> <dir>                  the files of the commit
#                                                   <ref> in <dir>
#        copy.sh commit <dir> <identity> <message>  <dir> as a Git repository
#                                                   on the branch main, with
#                                                   one commit of its files by
#                                                   <identity>
#        copy.sh link <dir>                         node_modules, .venv, and
#                                                   frontend/node_modules of
#                                                   this checkout, linked into
#                                                   <dir>
#
# Run from the root of the repository.
set -euo pipefail

# Git's variables that select a repository would make the commands below work
# on this checkout instead of the copy, as under a Git hook.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX

repo=$(git rev-parse --show-toplevel)

files() {
  local ref="$1" dir="$2"
  mkdir -p "$dir"
  git -C "$repo" archive --format=tar "$ref" | tar -x -C "$dir"
}

commit() {
  local dir="$1" identity="$2" message="$3"
  (
    cd "$dir"
    git init --quiet --initial-branch=main
    git config user.name "$identity"
    git config user.email "$identity@example.invalid"
    mkdir -p .git/info
    printf 'node_modules\n.venv\n' >> .git/info/exclude
    git add --all
    git commit --quiet --message "$message"
  )
}

# A copy that a check reads needs no dependencies of its own. One that builds
# the frontend does: Next.js does not build from a node_modules that links out
# of the copy.
link() {
  local dir="$1" path
  for path in node_modules .venv frontend/node_modules; do
    if [ -e "$repo/$path" ] && [ ! -e "$dir/$path" ]; then
      ln -s "$repo/$path" "$dir/$path"
    fi
  done
}

case "${1:-}" in
  files) files "${2:?usage: copy.sh files <ref> <dir>}" "${3:?usage: copy.sh files <ref> <dir>}" ;;
  commit) commit "${2:?usage: copy.sh commit <dir> <identity> <message>}" "${3:?usage: copy.sh commit <dir> <identity> <message>}" "${4:?usage: copy.sh commit <dir> <identity> <message>}" ;;
  link) link "${2:?usage: copy.sh link <dir>}" ;;
  *)
    echo "usage: copy.sh files <ref> <dir> | commit <dir> <identity> <message> | link <dir>" >&2
    exit 2
    ;;
esac
