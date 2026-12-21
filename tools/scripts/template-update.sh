#!/usr/bin/env bash
# Take a later version of the template into this repository (TPL-0029). The
# template at the version that .template-origin.toml names and at <version>
# is fetched into a directory outside the working tree, each version is
# initialized there by its own init with the arguments that the record
# names, and the diff between the two results is applied to this repository
# as a three-way merge. The command commits nothing.
#
# Usage: template-update.sh [--dry-run] [--template <url or path>]
#          [--from <tag or commit>] [--module <path>] [--name <name>]
#          [--keep-samples true|false] <version>
#
# `make template-update VERSION=<tag>` runs it, from the root of the
# repository (docs/guides/template-update.md). A repository whose version of
# the template has no such target runs this script of the version that it
# takes, once; the guide says how. The script therefore needs no other file
# of the repository: Git, mise, and the files of the template are enough.
#
# The steps:
#   1. The working tree holds nothing uncommitted, so that `git reset --hard`
#      undoes the update. A dry run only says so.
#   2. The template is fetched from --template, or else from the url of the
#      record: its default branch and its tags, into a bare repository of its
#      own. --template serves a fork, a mirror, or a local clone, and the test
#      of the update. The version that the repository is on is the commit of
#      the record. A repository that GitHub created from the template names a
#      commit of its own there, and the tree of the record finds the commit of
#      the template: the tag of the version of the record first, then any
#      commit. --from names it where neither is found.
#   3. Each version is checked out of that repository, and the init of that
#      version runs there with the arguments of the table [init] of the
#      record, one flag -<name>=<value> for each line. --module, --name, and
#      --keep-samples give them once, for a record of an init that wrote
#      none, and replace those of the record. init is built with the Go that
#      the version pins in its mise.toml and mise.lock, which mise installs
#      where it is missing, and without the network otherwise: init imports
#      the standard library alone (tools/init). init writes the commit that it
#      runs on into its starter files, so that a project finds the samples in
#      its own history, and the translations of those files name the hash of
#      their English text. Both copies get the commit of the table [starter]
#      of the record there instead, with the hashes that follow from it, so
#      that those lines differ in neither copy, and the repository keeps its
#      own. A record without that table names the commit that init ran on,
#      which is the same.
#   4. The two results, without their records, become two commits, the newer
#      a child of the older, and the tree of HEAD a third commit, another
#      child of the older. `git merge-tree` merges the third with the newer:
#      the diff between the two copies, applied to this repository, with the
#      older copy as the base. Git merges each file in three ways, follows a
#      file that the template renamed, keeps a change of the project, and
#      leaves a conflict, in the style diff3, where both changed the same
#      lines. The merge runs in the repository of the template, which reads
#      the objects of this repository and writes none of them.
#   5. Unless it is a dry run, the objects of the result are fetched into this
#      repository, the result is read into the index and the working tree,
#      and each conflict gets its stages in the index, as after `git merge`:
#      `git commit` refuses until each is resolved. The record of the newer
#      copy replaces .template-origin.toml: its version, commit, tree, day,
#      and the arguments, and the commit of the starter files of the
#      repository.
#
# Output: the paths that took the new content of the template; the conflicts,
# one line each, `<file>:<line>: [template-update/conflict] <message of Git>`;
# and what to do next. Progress goes to the standard error.
#
# Exit status: 0 when the update left no conflict, or a dry run ended; 1 when
# it left conflicts to resolve; 2 when it refused or failed, and then it
# changed nothing in the repository.
set -euo pipefail

usage() {
  echo "usage: template-update.sh [--dry-run] [--template <url or path>] [--from <tag or commit>] [--module <path>] [--name <name>] [--keep-samples true|false] <version>" >&2
  exit 2
}

# fail <message>: the update stops, and has changed nothing.
fail() {
  printf 'template-update: %s\n' "$*" >&2
  exit 2
}

# say <message>: what the update does while a person waits.
say() {
  printf 'template-update: %s\n' "$*" >&2
}

dry_run=0
source=""
from=""
version=""
given=() # name=value of each argument of init on the command line
while [ "$#" -gt 0 ]; do
  case "$1" in
    --dry-run) dry_run=1 ;;
    --template | --from | --module | --name | --keep-samples)
      [ "$#" -ge 2 ] || usage
      case "$1" in
        --template) source=$2 ;;
        --from) from=$2 ;;
        *) given+=("${1#--}=$2") ;;
      esac
      shift
      ;;
    -*) usage ;;
    *)
      [ -z "$version" ] || usage
      version=$1
      ;;
  esac
  shift
done
[ -n "$version" ] || fail "name the version of the template to take: make template-update VERSION=<tag>"

# Git's variables that select a repository would point the commands below at
# another one, as under a Git hook.
for variable in $(git rev-parse --local-env-vars); do
  unset "$variable"
done

# git merge-tree --write-tree came with Git 2.38.
read -r major minor < <(git version | sed -n 's/^git version \([0-9]*\)\.\([0-9]*\).*/\1 \2/p')
if [ "${major:-0}" -lt 2 ] || { [ "${major:-0}" -eq 2 ] && [ "${minor:-0}" -lt 38 ]; }; then
  fail "the update needs Git 2.38 or later, and this is $(git version)"
fi

top=$(git rev-parse --show-toplevel 2> /dev/null) || fail "run it in the repository that takes the update"
cd "$top"
record=.template-origin.toml
starter=tools/init/starter
git rev-parse --verify --quiet 'HEAD^{commit}' > /dev/null || fail "the repository has no commit yet"
[ -f "$record" ] || fail "$record is missing: make init writes it, with the version of the template that the repository was made from (docs/guides/template-update.md)"

if [ -n "$(git status --porcelain)" ]; then
  if [ "$dry_run" = 1 ]; then
    say "the working tree has changes that are not committed: the dry run reads HEAD, and a real run would refuse to start"
  else
    fail "the working tree has changes that are not committed. Commit or stash them first: the update commits nothing, so that git reset --hard undoes it, which a clean working tree alone allows.
$(git status --short | sed 's/^/  /')"
  fi
fi

# field <key>: the value of the line <key> = "<value>" of the record, before
# its first table.
field() {
  awk -v key="$1" '
    /^\[/ { exit }
    index($0, key " = \"") == 1 && value == "" {
      value = substr($0, length(key) + 5)
      sub(/"[[:space:]]*$/, "", value)
      print value
    }
  ' "$record"
}

# table_field <table> <key>: the value of the line <key> = "<value>" in the
# table [<table>] of the record.
table_field() {
  awk -v table="[$1]" -v key="$2" '
    /^\[/ { current = $0; next }
    current == table && index($0, key " = \"") == 1 && value == "" {
      value = substr($0, length(key) + 5)
      sub(/"[[:space:]]*$/, "", value)
      print value
    }
  ' "$record"
}

# The arguments of init: the lines of the table [init] of the record, as
# name=value, a string without its quotes, then those of the command line,
# which replace them.
arguments=()
while IFS= read -r argument; do
  arguments+=("$argument")
done < <(awk '
  /^\[/ { table = $0; next }
  table == "[init]" && /^[A-Za-z0-9_-]+ = / {
    name = $1
    value = substr($0, length(name) + 4)
    sub(/[[:space:]]+$/, "", value)
    if (value ~ /^".*"$/) value = substr(value, 2, length(value) - 2)
    print name "=" value
  }
' "$record")
for argument in ${given[@]+"${given[@]}"}; do
  kept=()
  for other in ${arguments[@]+"${arguments[@]}"}; do
    [ "${other%%=*}" = "${argument%%=*}" ] || kept+=("$other")
  done
  arguments=(${kept[@]+"${kept[@]}"} "$argument")
done

# argument <name>: its value, or nothing.
argument() {
  local each
  for each in ${arguments[@]+"${arguments[@]}"}; do
    if [ "${each%%=*}" = "$1" ]; then
      printf '%s\n' "${each#*=}"
    fi
  done
}

if [ -z "$(argument module)" ]; then
  fail "$record names no arguments of init: the init that wrote it was older than the update. Give them once, as make init was given them: make template-update VERSION=$version MODULE=<module path> [NAME=<name>] [KEEP_SAMPLES=1] (docs/guides/template-update.md)"
fi
keep=$(argument keep-samples)
case "$keep" in
  true) [ -d "$starter" ] || fail "the arguments say keep-samples = true, and $starter is gone: make init removed the samples. Pass KEEP_SAMPLES=0, or set keep-samples = false in $record" ;;
  false | "") [ ! -d "$starter" ] || fail "the samples are still here ($starter), and the arguments say that make init removed them. Pass KEEP_SAMPLES=1" ;;
  *) fail "keep-samples is true or false, not $keep" ;;
esac
flags=()
for each in "${arguments[@]}"; do
  flags+=("-$each")
done

source=${source:-$(field url)}
[ -n "$source" ] || fail "$record names no url of the template: name it with TEMPLATE=<url or path>"
if [ -d "$source" ]; then
  source=$(cd "$source" && pwd -P)
fi
commit=$(field commit)
tree=$(field tree)
release=$(field version)
# The commit that the starter files of the repository name: that of the
# table [starter], or for a record of an earlier init, the commit that init
# ran on. A repository that kept the samples has no starter files.
samples=""
if [ "$keep" != true ]; then
  samples=$(table_field starter commit)
  samples=${samples:-$commit}
  [[ "$samples" =~ ^[0-9a-f]{40}$ ]] || samples=""
fi

work_tmp=$(mktemp -d "${TMPDIR:-/tmp}/template-update.XXXXXX") || fail "cannot make a temporary directory"
work=$(cd "$work_tmp" && pwd -P)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM
template="$work/template.git"
# mise gives each version of the template the Go that it pins, as it gives
# this repository its own.
export MISE_TRUSTED_CONFIG_PATHS="${MISE_TRUSTED_CONFIG_PATHS:+$MISE_TRUSTED_CONFIG_PATHS:}$work"

# tgit: git in the repository of the template, where no hook of the user runs
# and the commits that the merge needs have an identity of their own.
tgit() {
  git -C "$template" -c core.hooksPath=/dev/null -c user.name=template-update \
    -c user.email=template-update@example.invalid "$@"
}

say "fetching the template from $source"
git init --quiet --bare "$template"
# --update-shallow takes the tags of a shallow clone too, such as a checkout
# of CI.
tgit fetch --quiet --no-tags --update-shallow "$source" '+HEAD:refs/source/head' '+refs/tags/*:refs/tags/*' \
  > "$work/fetch.log" 2>&1 || fail "cannot fetch the template from $source: $(cat "$work/fetch.log")"

# commit_of <tag or commit>: the commit, or nothing.
commit_of() {
  tgit rev-parse --verify --quiet "refs/tags/$1^{commit}" || tgit rev-parse --verify --quiet "$1^{commit}" || true
}

# label <commit>: the tag of a release at the commit and the short hash, or
# the short hash alone.
label() {
  local tag short
  tag=$(tgit tag --points-at "$1" --list 'v*' --sort=-version:refname | sed -n 1p)
  short=$(tgit rev-parse --short "$1")
  if [ -n "$tag" ]; then
    printf '%s (%s)\n' "$tag" "$short"
  else
    printf '%s\n' "$short"
  fi
}

target=$(commit_of "$version")
[ -n "$target" ] || fail "the template has no tag $version. Its newest tags: $(tgit tag --list 'v*' --sort=-version:refname | sed -n 1,5p | tr '\n' ' ')"

start=""
if [ -n "$from" ]; then
  start=$(commit_of "$from")
  [ -n "$start" ] || fail "the template has no tag and no commit $from"
else
  if [ -n "$commit" ] && tgit cat-file -e "$commit^{commit}" 2> /dev/null; then
    start=$commit
  fi
  if [ -z "$start" ] && [ -n "$release" ] && [ -n "$tree" ]; then
    tagged=$(commit_of "v$release")
    if [ -n "$tagged" ] && [ "$(tgit rev-parse "$tagged^{tree}")" = "$tree" ]; then
      start=$tagged
    fi
  fi
  if [ -z "$start" ] && [ -n "$tree" ]; then
    start=$(tgit log --all --format='%H %T' | awk -v tree="$tree" '$2 == tree && start == "" { start = $1 } END { print start }')
  fi
  [ -n "$start" ] || fail "the template has no commit $commit, and none with the tree $tree, which $record names: the files changed before make init ran. Name the tag or the commit of the template that the repository was made from: FROM=<tag or commit>"
fi
from_label=$(label "$start")
to_label=$(label "$target")
if [ "$start" = "$target" ]; then
  echo "Nothing to take: the repository is on the template at $to_label already."
  exit 0
fi
if tgit merge-base --is-ancestor "$target" "$start" 2> /dev/null; then
  fail "$version is older than the version that the repository is on, $from_label: the update takes a later version"
fi

# initialize <dir> <commit>: the template at the commit, in <dir>,
# initialized by its own init, built with the Go that it pins.
initialize() {
  local dir="$1" at go
  at=$(label "$2")
  tgit worktree add --quiet --detach "$dir" "$2" > "$dir.log" 2>&1 \
    || fail "cannot check out the template at $at: $(cat "$dir.log")"
  if ! go=$(cd "$dir" && mise install --quiet go > "$dir.log" 2>&1 && mise which go 2>> "$dir.log"); then
    fail "cannot install the Go that the template pins at $at in its mise.toml: $(cat "$dir.log")"
  fi
  (cd "$dir/tools" && GOTOOLCHAIN=local GOFLAGS=-mod=readonly GOPROXY=off GOWORK=off "$go" build -o "$dir.init" ./init) \
    > "$dir.log" 2>&1 || fail "the init of the template at $at does not build: $(cat "$dir.log")"
  "$dir.init" -C "$dir" "${flags[@]}" > "$dir.log" 2>&1 \
    || fail "the init of the template at $at fails with ${flags[*]}: $(cat "$dir.log")"
}

# sha256 <file>: the SHA-256 of the file, in hex.
sha256() {
  if command -v sha256sum > /dev/null; then
    sha256sum < "$1"
  else
    shasum -a 256 < "$1"
  fi | sed 's/ .*//'
}

# result <dir>: the tree of what init left in <dir>, without the record, and
# with the commit of the starter files of the repository in place of the
# commit of the copy. A translation whose English file names that commit gets
# the hash of the new English text in its last line, as init gives it
# (TPL-0021).
result() {
  local dir="$1" head file translation name
  head=$(git -C "$dir" rev-parse HEAD)
  git -C "$dir" add --all
  if [ -n "$samples" ] && [ "$head" != "$samples" ]; then
    git -C "$dir" grep --cached -l -z -F -e "$head" -- . ":(exclude)$record" > "$dir.hash" || true
    while IFS= read -r -d '' file; do
      sed "s/$head/$samples/g" "$dir/$file" > "$dir.file"
      cat "$dir.file" > "$dir/$file"
    done < "$dir.hash"
    while IFS= read -r -d '' file; do
      case "$file" in
        *.ja.md) continue ;;
        *.md) translation=${file%.md}.ja.md ;;
        *) continue ;;
      esac
      if [ -f "$dir/$translation" ]; then
        name=$(basename "$file")
        sed "s|^<!-- i18n-source: $name sha256:[0-9a-f]* -->\$|<!-- i18n-source: $name sha256:$(sha256 "$dir/$file") -->|" \
          "$dir/$translation" > "$dir.file"
        cat "$dir.file" > "$dir/$translation"
      fi
    done < "$dir.hash"
    git -C "$dir" add --all
  fi
  git -C "$dir" rm --cached --quiet --ignore-unmatch -- "$record"
  git -C "$dir" write-tree
}

say "initializing the template at $from_label and at $to_label"
initialize "$work/old" "$start"
initialize "$work/new" "$target"
[ -f "$work/new/$record" ] || fail "the init of the template at $to_label wrote no $record"
old_tree=$(result "$work/old")
new_tree=$(result "$work/new")

# The merge reads the tree of HEAD from the objects of this repository.
git rev-parse --path-format=absolute --git-path objects >> "$template/objects/info/alternates"
base=$(tgit commit-tree -m "The template at $from_label, initialized" "$old_tree")
theirs=$(tgit commit-tree -p "$base" -m "The template at $to_label, initialized" "$new_tree")
ours=$(tgit commit-tree -p "$base" -m "The repository" "$(git rev-parse 'HEAD^{tree}')")
# The names of the two sides label the markers of a conflict.
side="template-$version"
git check-ref-format "refs/heads/$side" || side=template
tgit update-ref refs/heads/project "$ours"
tgit update-ref "refs/heads/$side" "$theirs"

say "merging the changes of the template between $from_label and $to_label"
status=0
tgit -c merge.conflictStyle=diff3 -c merge.renames=true -c merge.directoryRenames=conflict \
  merge-tree --write-tree -z project "$side" > "$work/merge" 2> "$work/merge.log" || status=$?
case "$status" in
  0 | 1) ;;
  *) fail "git merge-tree fails: $(cat "$work/merge.log")" ;;
esac

# The output of git merge-tree -z: the tree, and with conflicts the stages of
# each conflicted path, an empty entry, and the messages, each as the number
# of its paths, the paths, its type, and its text.
: > "$work/index"     # input of git update-index -z --index-info
: > "$work/conflicts" # one conflicted path a line
: > "$work/messages"  # <path> TAB <message>, a line each
{
  IFS= read -r -d '' merged
  if [ "$status" = 1 ]; then
    previous=""
    while IFS= read -r -d '' entry && [ -n "$entry" ]; do
      path=${entry#*$'\t'}
      if [ "$path" != "$previous" ]; then
        # A path leaves stage 0 before it takes its higher stages.
        printf '0 0000000000000000000000000000000000000000\t%s\0' "$path" >> "$work/index"
        printf '%s\n' "$path" >> "$work/conflicts"
        previous=$path
      fi
      printf '%s\0' "$entry" >> "$work/index"
    done
    while IFS= read -r -d '' count; do
      paths=()
      n=0
      while [ "$n" -lt "$count" ]; do
        IFS= read -r -d '' path
        paths+=("$path")
        n=$((n + 1))
      done
      IFS= read -r -d '' type
      IFS= read -r -d '' message
      [ "$type" != Auto-merging ] || continue
      message=$(printf '%s' "$message" | tr '\n' ' ' | sed 's/ *$//')
      for path in ${paths[@]+"${paths[@]}"}; do
        printf '%s\t%s\n' "$path" "$message" >> "$work/messages"
      done
    done
  fi
} < "$work/merge"

# conflicted <path>: whether the merge left a conflict at the path.
conflicted() {
  grep -Fxq -- "$1" "$work/conflicts"
}

# The paths that take the new content of the template: what the merge
# changes in the tree of HEAD, but for the conflicts.
taken=0
: > "$work/taken"
: > "$work/paths" # one path a line, as it is after the update
tgit diff-tree -r -z -M --name-status "$ours^{tree}" "$merged" > "$work/changes"
while IFS= read -r -d '' code; do
  IFS= read -r -d '' path
  case "$code" in
    R* | C*)
      IFS= read -r -d '' renamed
      if conflicted "$renamed"; then
        continue
      fi
      printf '  %-9s %s -> %s\n' renamed "$path" "$renamed" >> "$work/taken"
      printf '%s\n' "$renamed" >> "$work/paths"
      ;;
    *)
      if conflicted "$path"; then
        continue
      fi
      case "$code" in
        A) word=added ;;
        D) word=deleted ;;
        T) word=retyped ;;
        *) word=modified ;;
      esac
      printf '  %-9s %s\n' "$word" "$path" >> "$work/taken"
      printf '%s\n' "$path" >> "$work/paths"
      ;;
  esac
  taken=$((taken + 1))
done < "$work/changes"

# The line of each conflict: the first marker in the merged file, or 1 for a
# conflict without markers, such as a file that the template deleted and the
# repository changed, or a binary file.
conflicts=0
: > "$work/findings"
while IFS= read -r path; do
  line=$( (tgit cat-file blob "$merged:$path" 2> /dev/null || true) | grep -n '^<<<<<<< ' | sed -n '1s/:.*//p') || true
  message=$(P="$path" awk -F '\t' '$1 == ENVIRON["P"] { printf "%s%s", sep, $2; sep = "; " }' "$work/messages")
  printf '%s:%s: [template-update/conflict] %s\n' "$path" "${line:-1}" "${message:-both the repository and the template changed it}" >> "$work/findings"
  conflicts=$((conflicts + 1))
done < "$work/conflicts"

# The lockfiles and the generated files among the paths that changed, which
# the tools of the repository write again rather than a person
# (.gitattributes).
cat "$work/conflicts" >> "$work/paths"
grep -E '(^|/)(mise\.lock|pnpm-lock\.yaml|uv\.lock|go\.sum|[^/]*lock\.hcl)$|\.gen\.[a-z]+$|^docs/generated/|^docs/adr/README(\.ja)?\.md$' \
  "$work/paths" | sort -u > "$work/generated" || true

# The record of the newer copy, with the commit of the starter files of the
# repository, and the version and the commit that it names.
awk -v commit="$samples" '
  /^\[/ { table = $0 }
  table == "[starter]" && /^commit = / && commit != "" { $0 = "commit = \"" commit "\"" }
  { print }
' "$work/new/$record" > "$work/record"
recorded=$(awk '/^\[/ { exit } /^(version|commit) = / { gsub(/"/, ""); printf "%s%s %s", sep, $1, $3; sep = ", " }' "$work/record")

if [ "$dry_run" = 1 ]; then
  echo "Dry run: taking the template from $from_label to $to_label would change this repository as follows. Nothing was written."
  echo
  echo "These paths would take the new content of the template ($taken):"
  cat "$work/taken"
  echo "  modified  $record  ($recorded)"
  if [ "$conflicts" -gt 0 ]; then
    echo
    echo "These paths would conflict: both the repository and the template changed them ($conflicts):"
    cat "$work/findings"
  fi
  echo
  echo "Run it again without DRY_RUN=1 to take it."
  exit 0
fi

# The objects of the result, the base, and the newer copy, which the index
# and the stages of the conflicts name, into this repository.
tgit update-ref refs/heads/result "$(tgit commit-tree -p "$ours" -m "The update" "$merged")"
git fetch --quiet --no-tags --no-write-fetch-head "$template" refs/heads/result "refs/heads/$side" \
  > "$work/objects.log" 2>&1 || fail "cannot copy the objects of the update into the repository: $(cat "$work/objects.log")"
git read-tree -m -u HEAD "$merged" > "$work/read-tree.log" 2>&1 \
  || fail "cannot write the update into the working tree, which is as it was: $(cat "$work/read-tree.log")"
if [ -s "$work/index" ]; then
  git update-index -z --index-info < "$work/index" || {
    printf 'template-update: cannot mark the conflicts in the index. The working tree holds the update; git reset --hard undoes it.\n' >&2
    exit 2
  }
fi
cat "$work/record" > "$record"
git add -- "$record"

echo "Took the template from $from_label to $to_label into the working tree and the index. Nothing is committed."
echo
echo "These paths took the new content of the template ($taken):"
cat "$work/taken"
echo "  modified  $record  ($recorded)"
if [ "$conflicts" -gt 0 ]; then
  echo
  echo "These paths have conflicts: both the repository and the template changed them ($conflicts):"
  cat "$work/findings"
fi
echo
echo "Next:"
step=1
if [ "$conflicts" -gt 0 ]; then
  echo "  $step. Resolve each conflict, then mark it resolved: git add <file>, or git rm <file>. In a file with markers, <<<<<<< project starts the lines of this repository, ||||||| those of the template at $from_label, and ======= those of the template at $to_label. git checkout --theirs <file> takes the file of the template, and --ours that of the repository."
  step=$((step + 1))
fi
if [ -s "$work/generated" ]; then
  echo "  $step. These lockfiles and generated files changed: $(tr '\n' ' ' < "$work/generated" | sed 's/ *$//'). Merge none by hand: where one has a conflict, take that of the template (git checkout --theirs <file>), then write them again from the sources: make gen, and for a lockfile the command that docs/guides/template-update.md names."
  step=$((step + 1))
fi
echo "  $step. Run make setup, then make check. Then commit: git commit --message \"chore: take the template at $version\""
echo "To undo the update: git reset --hard"
if [ "$conflicts" -gt 0 ]; then
  exit 1
fi
