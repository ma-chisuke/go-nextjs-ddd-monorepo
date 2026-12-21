#!/usr/bin/env bash
# The test of `make template-update` (TPL-0029): a repository that init made
# from one version of the template takes a later version, and keeps what it
# changed itself.
#
# It runs tools/scripts/template-update.sh and tools/init of the working
# tree. The update of the last release takes HEAD, so commit before it runs.
# It has two parts:
#
#   1. The cases of the merge, on a small template of two versions that the
#      test writes, with the init, the Go, and the mise.toml of the working
#      tree. A project made from the first version changed some files, and
#      takes the second. The update refuses a working tree with changes, and
#      a record without the arguments of init unless they are given; a dry
#      run writes nothing. Then a file that only the template changed takes
#      the new content, also where init replaced the names in it, and a file
#      that only the project changed keeps it; a file that both changed comes
#      out as a conflict, also a binary one and one that the template
#      deleted, and keeps the change of the project; the template adds,
#      deletes, renames, and makes executable; the starter files keep the
#      commit of the project, with the hash of the translation; the record
#      names the second version, and `git reset --hard` undoes it all.
#   2. The last release: the newest tag of the form v<version>, copied as a
#      repository of its own, as GitHub creates one from a template, and
#      initialized by its own init. In one copy that changed nothing, the
#      update to HEAD leaves no conflict and a record that names HEAD, and
#      `make check` passes after it. In a second copy, a file that the update
#      changes was rewritten by the project: it comes out as a conflict, with
#      the text of the project in it.
#
# A clone without the tags of the releases cannot start from the last one:
# the test fails when the manifest of release-please names a release and no
# tag exists, before it copies anything. CI fetches the tags for it
# (.github/workflows/ci.yml). Before the first release, part 2 has nothing to
# start from. In a repository that init made, which holds .template-origin.toml,
# the template is elsewhere, and the test proves nothing.
#
# Each finding is one line, `<file>:<line>: [template-update/<rule>]
# <message>`, followed by what the update printed. The copies are removed at
# the end. With VERBOSE=1, the output of `make check` in the copy is printed
# when it passes, too.
#
# Usage: template-update-test.sh   (from the root of the repository)
set -uo pipefail

verbose="${VERBOSE:-0}"
# Nothing from the calling make or the scope of a check may reach the copies:
# their checks look at every file, with no time budget, as in a new clone.
unset MAKEFLAGS MFLAGS MAKELEVEL MAKEOVERRIDES CHECK_SCOPE CHECK_FILES CHECK_BASE CHECK_STATE_DIR VERBOSE
for variable in $(git rev-parse --local-env-vars); do
  unset "$variable"
done

cd "$(git rev-parse --show-toplevel)" || exit 2
repo=$PWD
make_cmd="${MAKE:-make}"
record=.template-origin.toml
module=github.com/example/shop
name=shop

status=0
finding() {
  printf '%s:%s: [template-update/%s] %s\n' "$1" "$2" "$3" "$4"
  status=1
}

# indent <file>: the file, as the detail of the finding before it.
indent() {
  sed 's/^/    /' "$1"
}

if [ -f "$record" ]; then
  exit 0
fi

# The release to start from: the newest tag of a version.
release=$(git tag --list 'v[0-9]*' --sort=-version:refname | sed -n 1p)
if [ -z "$release" ]; then
  manifest=$(sed -n 's/^ *"\." *: *"\([^"]*\)".*/\1/p' .github/release-please-manifest.json 2> /dev/null)
  if [ -n "$manifest" ] && [ "$manifest" != 0.0.0 ]; then
    finding .github/release-please-manifest.json 1 tags "the template has the release $manifest, and this clone has no tag v<version>: the test starts from the last release. Fetch the tags: git fetch --tags"
    exit 1
  fi
fi

work_tmp=$(mktemp -d "${TMPDIR:-/tmp}/template-update-test.XXXXXX") || exit 2
work=$(cd "$work_tmp" && pwd -P) || exit 2
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM
update="$repo/tools/scripts/template-update.sh"
# mise gives the copies the pinned tools, as it does this checkout.
export MISE_TRUSTED_CONFIG_PATHS="${MISE_TRUSTED_CONFIG_PATHS:+$MISE_TRUSTED_CONFIG_PATHS:}$work"
export GIT_AUTHOR_NAME=template-update-test GIT_AUTHOR_EMAIL=template-update-test@example.invalid
export GIT_COMMITTER_NAME=template-update-test GIT_COMMITTER_EMAIL=template-update-test@example.invalid

# commit <dir> <message>: everything in <dir>, as a commit.
commit() {
  (cd "$1" && git add --all && git -c commit.gpgsign=false commit --quiet --no-verify --message "$2")
}

# repository <dir> <message>: the files in <dir> as a Git repository of their
# own, with one commit, as GitHub creates one from a template.
repository() {
  (cd "$1" && git init --quiet --initial-branch=main && mkdir -p .git/info \
    && printf 'node_modules\n.venv\n' >> .git/info/exclude) && commit "$1" "$2"
}

# updated <dir> <out> <argument>...: the update in <dir>, its output in <out>,
# its standard error in <out>.err. It prints its exit status.
updated() {
  local dir="$1" out="$2" code=0
  shift 2
  (cd "$dir" && "$update" "$@") > "$out" 2> "$out.err" || code=$?
  printf '%s\n' "$code"
}

# expect <code> <wanted> <file> <what>: a finding with the output of the
# update in <file> when the exit status is not the one wanted.
expect() {
  if [ "$1" != "$2" ]; then
    finding tools/scripts/template-update.sh 1 "$4" "exits with $1, and should with $2:"
    indent "$3"
    indent "$3.err"
    return 1
  fi
}

# content <dir> <path> <text>: the file holds the text, with the escapes of
# printf %b.
content() {
  printf '%b' "$3" > "$work/expected"
  if ! cmp -s "$work/expected" "$1/$2"; then
    finding tools/scripts/template-update.sh 1 merge "$2 should hold $(od -c "$work/expected" | sed -n 1p | cut -c9-), and holds $(od -c "$1/$2" 2> /dev/null | sed -n 1p | cut -c9-)"
  fi
}

# sha256 <file>: the SHA-256 of the file, in hex.
sha256() {
  if command -v sha256sum > /dev/null; then
    sha256sum < "$1"
  else
    shasum -a 256 < "$1"
  fi | sed 's/ .*//'
}

# names <file> <text>: the output of the update in <file> holds the text.
names() {
  grep -Fq -- "$2" "$1" || {
    finding tools/scripts/template-update.sh 1 report "the update should print \"$2\":"
    indent "$1"
  }
}

# The small template: its first version, then its second, each tagged. The
# init of HEAD, built with the Go of HEAD that mise.toml pins.
template="$work/template"
mkdir -p "$template/tools/init/starter" "$template/.claude/skills/triage-feedback" "$template/.github" "$template/renamed"
cp tools/init/main.go "$template/tools/init/main.go"
printf 'module github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools\n\ngo %s\n' "$(sed -n 's/^go //p' tools/go.mod)" > "$template/tools/go.mod"
cp mise.toml mise.lock "$template/"
printf '# Check feedback on the template\n' > "$template/.claude/skills/triage-feedback/SKILL.md"
printf '{\n  ".": "1.0.0"\n}\n' > "$template/.github/release-please-manifest.json"
printf '# go-nextjs-ddd-monorepo\n' > "$template/README.md"
printf '# go-nextjs-ddd-monorepo\n\n<!-- i18n-source: README.md sha256:0 -->\n' > "$template/README.ja.md"
printf '# go-nextjs-ddd-monorepo\n\nThe samples are at init:template:commit.\n\nThe first version.\n' > "$template/tools/init/starter/README.md.starter"
printf '# go-nextjs-ddd-monorepo\n\n見本は init:template:commit にある。\n\n<!-- i18n-source: README.md sha256:0 -->\n' > "$template/tools/init/starter/README.ja.md.starter"
printf 'one\n' > "$template/only-template.txt"
printf 'one\n' > "$template/only-project.txt"
printf '1\n2\n3\n' > "$template/both.txt"
printf 'gone\n' > "$template/deleted.txt"
printf 'kept\n' > "$template/deleted-changed.txt"
printf 'line %s\n' 1 2 3 4 5 6 7 8 9 10 > "$template/renamed/old.txt"
printf 'echo run\n' > "$template/run.sh"
printf 'a\0b' > "$template/image.bin"
printf 'c\0d' > "$template/logo.bin"
printf 'module github.com/ma-chisuke/go-nextjs-ddd-monorepo\nfirst\n' > "$template/names.txt"
repository "$template" "The first version" && git -C "$template" tag v1.0.0
printf '{\n  ".": "2.0.0"\n}\n' > "$template/.github/release-please-manifest.json"
printf '# go-nextjs-ddd-monorepo\n\nThe samples are at init:template:commit.\n\nThe second version.\n' > "$template/tools/init/starter/README.md.starter"
printf 'two\n' > "$template/only-template.txt"
printf '1\ntemplate\n3\n' > "$template/both.txt"
rm "$template/deleted.txt" "$template/deleted-changed.txt"
git -C "$template" mv renamed/old.txt renamed/new.txt
printf 'line %s\n' 1 2 3 4 5 6 7 8 9 '10 template' > "$template/renamed/new.txt"
chmod +x "$template/run.sh"
printf 't\0t' > "$template/image.bin"
printf 'e\0f' > "$template/logo.bin"
printf 'module github.com/ma-chisuke/go-nextjs-ddd-monorepo\nsecond\n' > "$template/names.txt"
printf 'added\n' > "$template/added.txt"
printf 'template\n' > "$template/added-both.txt"
commit "$template" "The second version" && git -C "$template" tag v2.0.0
second=$(git -C "$template" rev-parse 'v2.0.0^{commit}')
second_tree=$(git -C "$template" rev-parse 'v2.0.0^{tree}')

# The project: the first version as a repository of its own, initialized by
# its init, then changed.
project="$work/project"
mkdir -p "$project"
git -C "$template" archive v1.0.0 | tar -x -C "$project"
repository "$project" "The template at v1.0.0"
first=$(git -C "$project" rev-parse HEAD)
if ! { (cd "$template/tools" && go build -o "$work/init" ./init) > "$work/build.log" 2>&1 \
  && "$work/init" -C "$project" -module github.com/acme/shop > "$work/init.log" 2>&1; }; then
  finding tools/init/main.go 1 init "the init of HEAD fails on the small template:"
  indent "$work/build.log"
  indent "$work/init.log" 2> /dev/null
  exit 1
fi
commit "$project" "chore: initialize from the template"
printf 'project\n' > "$project/only-project.txt"
printf '1\nproject\n3\n' > "$project/both.txt"
printf 'project\n' > "$project/deleted-changed.txt"
printf 'line %s\n' 1 '2 project' 3 4 5 6 7 8 9 10 > "$project/renamed/old.txt"
printf 'p\0p' > "$project/image.bin"
printf 'project\n' > "$project/added-both.txt"
commit "$project" "feat: change what a project changes"
cp "$project/$record" "$work/record-v1"

# A working tree with a change that is not committed: refused, and left as it
# was.
printf 'draft\n' > "$project/draft.txt"
code=$(updated "$project" "$work/dirty" --template "$template" v2.0.0)
expect "$code" 2 "$work/dirty" refuse
names "$work/dirty.err" "not committed"
if [ "$(git -C "$project" status --porcelain)" != "?? draft.txt" ]; then
  finding tools/scripts/template-update.sh 1 refuse "the update changed a working tree that it refused"
fi
rm "$project/draft.txt"

# A dry run: what would change, and nothing written.
code=$(updated "$project" "$work/dry" --dry-run --template "$template" v2.0.0)
expect "$code" 0 "$work/dry" dry-run
names "$work/dry" "modified  only-template.txt"
names "$work/dry" "both.txt:2: [template-update/conflict]"
if [ -n "$(git -C "$project" status --porcelain)" ]; then
  finding tools/scripts/template-update.sh 1 dry-run "a dry run changed the working tree:"
  git -C "$project" status --short | sed 's/^/    /'
fi

# The update.
code=$(updated "$project" "$work/update" --template "$template" v2.0.0)
expect "$code" 1 "$work/update" conflict
content "$project" only-template.txt 'two\n'
content "$project" only-project.txt 'project\n'
content "$project" names.txt 'module github.com/acme/shop\nsecond\n'
content "$project" added.txt 'added\n'
content "$project" renamed/new.txt "$(printf 'line %s\\n' 1 '2 project' 3 4 5 6 7 8 9 '10 template')"
content "$project" logo.bin 'e\0f'
content "$project" image.bin 'p\0p'
content "$project" deleted-changed.txt 'project\n'
for path in deleted.txt renamed/old.txt; do
  [ ! -e "$project/$path" ] || finding tools/scripts/template-update.sh 1 merge "the template deleted $path, and the update kept it"
done
[ "$(git -C "$project" ls-files --stage run.sh | cut -c1-6)" = 100755 ] \
  || finding tools/scripts/template-update.sh 1 merge "the template made run.sh executable, and the update did not"
for path in both.txt added-both.txt image.bin deleted-changed.txt; do
  names "$work/update" "$path:"
  [ -n "$(git -C "$project" ls-files --unmerged -- "$path")" ] \
    || finding tools/scripts/template-update.sh 1 conflict "the conflict in $path has no stages in the index, so git commit would take it"
done
names "$work/update" "both.txt:2: [template-update/conflict]"
if ! grep -q '^project$' "$project/both.txt" || ! grep -q '^template$' "$project/both.txt" \
  || ! grep -q '^<<<<<<< project$' "$project/both.txt"; then
  finding tools/scripts/template-update.sh 1 conflict "both.txt should hold the lines of the project and of the template between the markers of a conflict:"
  indent "$project/both.txt"
fi
content "$project" README.md "# shop\n\nThe samples are at $first.\n\nThe second version.\n"
if ! grep -Fxq "<!-- i18n-source: README.md sha256:$(sha256 "$project/README.md") -->" "$project/README.ja.md"; then
  finding tools/scripts/template-update.sh 1 starter "README.ja.md does not name the hash of README.md:"
  indent "$project/README.ja.md"
fi
for line in 'version = "2.0.0"' "commit = \"$second\"" "tree = \"$second_tree\"" 'module = "github.com/acme/shop"' "[starter]" "commit = \"$first\""; do
  grep -Fxq -- "$line" "$project/$record" || {
    finding "$record" 1 record "the update should write the line $line into the record:"
    indent "$project/$record"
  }
done
# The stages of a conflict: --theirs is the template, as the next steps say,
# and --ours the project.
git -C "$project" checkout --theirs -- both.txt
content "$project" both.txt '1\ntemplate\n3\n'
git -C "$project" checkout --ours -- both.txt
content "$project" both.txt '1\nproject\n3\n'
if (cd "$project" && git -c commit.gpgsign=false commit --quiet --no-verify --message "chore: take the template") > /dev/null 2>&1; then
  finding tools/scripts/template-update.sh 1 conflict "git commit took a working tree with conflicts"
fi

# Undone with git reset --hard.
git -C "$project" reset --quiet --hard
if [ -n "$(git -C "$project" status --porcelain --untracked-files=all)" ] || ! cmp -s "$project/$record" "$work/record-v1"; then
  finding tools/scripts/template-update.sh 1 undo "git reset --hard does not undo the update:"
  git -C "$project" status --short --untracked-files=all | sed 's/^/    /'
fi

# A record of an earlier init, without the tables: the arguments are given
# once, and the record has them afterwards.
awk '/^$/ { exit } { print }' "$work/record-v1" > "$project/$record"
commit "$project" "chore: a record of an earlier init"
code=$(updated "$project" "$work/old" --template "$template" v2.0.0)
expect "$code" 2 "$work/old" arguments
names "$work/old.err" "MODULE="
code=$(updated "$project" "$work/given" --template "$template" --module github.com/acme/shop v2.0.0)
expect "$code" 1 "$work/given" arguments
content "$project" README.md "# shop\n\nThe samples are at $first.\n\nThe second version.\n"
for line in "[init]" 'module = "github.com/acme/shop"' 'keep-samples = false' "commit = \"$first\""; do
  grep -Fxq -- "$line" "$project/$record" || {
    finding "$record" 1 record "the update of a record without arguments should write the line $line:"
    indent "$project/$record"
  }
done

# Before the first release, and at the commit of the release itself, there
# is nothing to take.
if [ -z "$release" ] || [ "$(git rev-parse "$release^{commit}")" = "$(git rev-parse HEAD)" ]; then
  [ "$status" -eq 0 ]
  exit
fi

# The last release, as a project: a copy of the tag in a repository of its
# own, initialized by the init of the tag, whose branch origin/main is the
# result of init.
clean="$work/clean"
changed="$work/changed"
mkdir -p "$clean"
if ! { git archive --format=tar "$release" | tar -x -C "$clean" && repository "$clean" "The template at $release" \
  && (cd "$clean/tools" && go build -o "$work/release-init" ./init) \
  && "$work/release-init" -C "$clean" -module "$module" -name "$name" && commit "$clean" "chore: initialize from the template" \
  && git -C "$clean" update-ref refs/remotes/origin/main HEAD; } > "$work/release.log" 2>&1; then
  finding tools/scripts/template-update-test.sh 1 release "cannot make a project of $release:"
  indent "$work/release.log"
  exit 1
fi
cp -R "$clean" "$changed"
head=$(git rev-parse HEAD)

# What the update would change, and in the second copy, the project rewrote a
# text file of them.
code=$(updated "$clean" "$work/release-dry" --dry-run --template "$repo" --module "$module" --name "$name" "$head")
expect "$code" 0 "$work/release-dry" release
rewritten=""
while read -r word path; do
  case "$path" in
    "$record"*) continue ;;
  esac
  if [ "$word" = modified ] && [ -f "$changed/$path" ] && grep -Iq . "$changed/$path"; then
    rewritten=$path
    break
  fi
done < <(grep '^  modified  ' "$work/release-dry")
# Where the commits since the release changed only what init removes, such as
# the samples, the update changes no file, and there is no conflict to prove
# here: part 1 proves it.
if [ -n "$rewritten" ]; then
  printf 'The project wrote this file.\n' > "$changed/$rewritten"
  commit "$changed" "feat: rewrite a file of the template"
  code=$(updated "$changed" "$work/release-changed" --template "$repo" --module "$module" --name "$name" "$head")
  expect "$code" 1 "$work/release-changed" release-conflict
  names "$work/release-changed" "$rewritten:1: [template-update/conflict]"
  if ! grep -q '^The project wrote this file\.$' "$changed/$rewritten" || ! grep -q '^<<<<<<< project$' "$changed/$rewritten"; then
    finding "$rewritten" 1 release-conflict "the update from $release overwrote the change of the project, instead of a conflict"
  fi
fi

# The update of the copy that changed nothing: no conflict, a record that
# names HEAD, and make check passes.
code=$(updated "$clean" "$work/release-update" --template "$repo" --module "$module" --name "$name" "$head")
if [ "$code" != 0 ]; then
  finding tools/scripts/template-update-test.sh 1 release "the update from $release to HEAD exits with $code in a copy that changed nothing; a conflict there comes from a change since the release:"
  indent "$work/release-update"
  indent "$work/release-update.err"
  exit 1
fi
for line in "commit = \"$head\"" "tree = \"$(git rev-parse 'HEAD^{tree}')\""; do
  grep -Fxq -- "$line" "$clean/$record" || {
    finding "$record" 1 record "the update to HEAD should write the line $line into the record:"
    indent "$clean/$record"
  }
done
commit "$clean" "chore: take the template at HEAD"
"$repo/tools/scripts/copy.sh" link "$clean"
if (cd "$clean" && CHECK_BUDGET=0 "$make_cmd" --no-print-directory check) > "$work/release.check" 2>&1; then
  if [ "$verbose" = 1 ]; then
    indent "$work/release.check"
  fi
else
  finding tools/scripts/template-update-test.sh 1 check "make check fails after the update from $release to HEAD, in a copy that changed nothing:"
  grep -v -E '^ok +' "$work/release.check" | sed 's/^/    /'
fi

# The script fails when it printed a finding.
[ "$status" -eq 0 ]
