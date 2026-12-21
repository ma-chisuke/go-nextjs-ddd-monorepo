# Take a later version of the template

A project that was made from the template takes its later versions with `make template-update` (TPL-0029).
The command initializes two copies of the template, one at the version that the project is on and one at the version that it takes, each by its own `make init` with the arguments that the project gave.
It merges the difference between the two into the repository in three ways: what the project changed stays, and where the project and the template changed the same lines, the command leaves a conflict for a person.
This guide tells you when to update, how to run the command, how to resolve what it leaves, and how to undo it.

## When to update

Take each release when it comes.
A wide step, over many releases, is one merge of all their changes, and its conflicts are harder to resolve.
Before you start, read the entries of `CHANGELOG.md` in the template between your version and the new one.
A release marks a change as breaking when `make check` fails in a project until the project changes a file of its own, or when a decision record no longer holds (TPL-0028, TPL-0029); its entry says what to do.

## Run the update

Commit or stash your changes first: the command refuses a working tree with changes, because `git reset --hard` must be able to undo the update.

```sh
make template-update VERSION=<tag> DRY_RUN=1   # print what would change; write nothing
make template-update VERSION=<tag>             # write it into the working tree and the index
```

| Variable | Meaning |
|---|---|
| `VERSION` | The tag of the template to take, or a commit. |
| `DRY_RUN=1` | Print the paths that would change and the conflicts, and write nothing. A dry run also runs with changes in the working tree, and reads `HEAD`. |
| `MODULE`, `NAME`, `KEEP_SAMPLES=1` | The arguments of `make init`, once, where `.template-origin.toml` has none (see "The first update of an earlier project"). They replace those of the record. |
| `TEMPLATE` | Another place to fetch the template from than the `url` of the record: a fork, a mirror, or a local clone. |
| `FROM` | The tag or the commit of the template that the project was made from, where the command cannot find it (see "What cannot be a start"). |

The update runs code of the template: it installs the Go that each version pins, and builds and runs the init of each. Take a version only from a template that you trust, and read the `url` of `.template-origin.toml` before the first update.

The command takes these steps.

1. It fetches the template from the `url` of `.template-origin.toml`, the default branch and the tags, into a temporary directory outside the working tree.
2. It finds the version that the project is on: the `commit` of the record. A repository that GitHub created from the template names a first commit of its own there, which the template does not have; the command then finds the commit of the template by the `tree` of the record.
3. It checks out both versions, builds the init of each with the Go that the version pins in its `mise.toml`, and runs it with the arguments of the table `[init]` of the record.
4. It merges the change between the two results into the tree of `HEAD`, with `git merge-tree`.
5. It writes the result into the working tree and the index, leaves each conflict in the index as `git merge` does, and writes the new version into `.template-origin.toml`. It commits nothing.

What you wait for: the fetch of the template (about 6 MB in December 2026), and where a version pins a Go that mise has not installed yet, the download of that Go, tens of megabytes.
Init is built without the network: it uses the standard library alone.
With the Go in place and the template in a local clone, the update of a project from v0.2.0 to a later commit took about five seconds on a laptop.

The command prints the paths that took the new content of the template, the conflicts, and what to do next:

```text
Took the template from v0.2.0 (ffbd869) to v0.3.0 (1a2b3c4) into the working tree and the index. Nothing is committed.

These paths took the new content of the template (398):
  modified  Makefile
  added     tools/scripts/template-update.sh
  modified  .template-origin.toml  (version 0.3.0, commit 1a2b3c4…)

These paths have conflicts: both the repository and the template changed them (1):
  docs/guides/deploy.md:42: [template-update/conflict] CONFLICT (content): Merge conflict in docs/guides/deploy.md

Next:
  1. Resolve each conflict, then mark it resolved: git add <file>, or git rm <file>. …
  2. These lockfiles and generated files changed: pnpm-lock.yaml. Merge none by hand: …
  3. Run make setup, then make check. Then commit: git commit --message "chore: take the template at v0.3.0"
To undo the update: git reset --hard
```

The command exits with 0 when it left no conflict, or a dry run ended; with 1 when it left conflicts; and with 2 when it refused or failed, and then it changed nothing.

## What happens to each file

| Case | Result |
|---|---|
| The template changed the file, and the project did not | The file takes the new content. |
| The project changed the file, and the template did not | The file keeps the change of the project. |
| Both changed the file, on different lines | Both changes, merged. |
| Both changed the same lines | A conflict, with markers in the file. |
| The template added a file | The file is added. Where the project has a file of the same name, a conflict. |
| The template deleted a file that the project did not change | The file is deleted. |
| The template deleted a file that the project changed | A conflict. The file of the project stays; `git rm` deletes it, `git add` keeps it. |
| The project deleted a file that the template changed | A conflict. The file of the template is in the working tree; `git rm` keeps it deleted. |
| The template renamed a file | Git follows the rename, and a change of the project moves with the file. |
| The project renamed a file | Git follows the rename, and a change of the template reaches the new place. |
| The template made a file executable, or not | The mode changes as the content would. |
| A binary file that both changed | A conflict without markers: the file of the project stays, and `git checkout --theirs` takes that of the template. |
| A file that `make init` removed, such as the samples | Nothing: neither copy has it. |
| A file that the project added | Nothing, unless the template adds a file of the same name. |
| A lockfile or a generated file | As any other file; see the next section. |

Git follows a rename where the old and the new file are similar enough, half of their content by default.
The starter files are what `make init` writes in the place of some files of the template (TPL-0026). The update applies to them what the template changed in its starter files.
Init writes into them the commit that holds the samples; the record keeps that commit in its table `[starter]`, and the update gives it to both copies, so that the line does not change.

## Resolve the conflicts

`git status` lists the conflicts as unmerged paths, and `git commit` refuses until each is resolved.
In a file with markers, the lines between `<<<<<<< project` and `|||||||` are those of the repository, the lines between `|||||||` and `=======` are those of the template at the old version, and the lines between `=======` and `>>>>>>> template-<version>` are those of the template at the new version.
Edit the file into what the project needs, remove the markers, and run `git add <file>`.

- `git checkout --theirs <file>` takes the file of the template at the new version, and `git checkout --ours <file>` that of the repository; `git add <file>` then marks it resolved.
- Where the project changed a file of the template that it does not own (see "Who owns which path"), take the change of the template, then apply again what the project needs. Send that need to the template as feedback ([guide](template-feedback.md)).
- Where a conflict is in a file that the project owns, keep the project, and take from the template what the release notes ask for.

## Lockfiles and generated files

Merge none of them by hand.
Where one has a conflict, take that of the template with `git checkout --theirs <file>`, then let the tools write it again from its sources, which the update merged:

| File | Command |
|---|---|
| `pnpm-lock.yaml` | `mise exec -- pnpm install` |
| `go.sum` | `mise exec -- go mod tidy` in the directory of the module |
| `mise.lock` | `make tools-lock` |
| `uv.lock` | `mise exec -- uv lock` |
| `infra/live/providers.lock.hcl` | `make infra-lock` |
| `*.gen.go`, `*.gen.ts`, `*.gen.json`, `docs/adr/README.md` | `make gen` |
| `docs/generated/edges.md` | `make gen` |
| `docs/generated/db/` | `make gen-db-docs`, which needs Docker |

Then run `git add` on each.
The command names the lockfiles and the generated files that changed in its next steps.

## After the update

1. Run `make setup`: the update can change the pinned tools, the dependencies, and the Git hooks.
2. Run `make gen`. It should change nothing; where it does, commit what it wrote with the update.
3. Run `make check`, and fix what it reports.
4. Read the records in `docs/adr/template/` that changed. Where a record of your own supersedes one of them (TPL-0001), check that your record still holds.
5. Commit the update as one commit, `chore: take the template at <version>`, and open a pull request: CI runs the slow checks there.

## Undo

Before you commit, `git reset --hard` returns the repository to `HEAD`: the working tree had no changes when the update started.
After you commit, revert the commit with `git revert`, or before you push, drop it with `git reset --hard HEAD~1`.

## The first update of an earlier project

The init of v0.2.0 and earlier recorded no arguments in `.template-origin.toml`.
Give them once, as you gave them to `make init`; the update writes them into the record:

```sh
make template-update VERSION=<tag> MODULE=github.com/<owner>/<repository> NAME=<project>
```

`NAME` defaults to the last element of `MODULE`, as in `make init`, and `KEEP_SAMPLES=1` says that the samples stayed.

A project on such a version has no target `template-update` either.
Run the script of the version that you take, once; the update brings the target:

```sh
curl -fsSL https://raw.githubusercontent.com/ma-chisuke/go-nextjs-ddd-monorepo/<tag>/tools/scripts/template-update.sh -o /tmp/template-update.sh
bash /tmp/template-update.sh --module github.com/<owner>/<repository> --name <project> <tag>
```

The script takes the same arguments as the target: `--dry-run`, `--template`, `--from`, `--module`, `--name`, and `--keep-samples true|false`.
A repository without `.template-origin.toml`, whose init was older than the record, writes the file by hand first, and commits it.
Its lines are those that this command prints for the commit on which `make init` ran:

```sh
git show --no-patch --format='url = "https://github.com/ma-chisuke/go-nextjs-ddd-monorepo"%ncommit = "%H"%ntree = "%T"%ndate = "%cs"' <commit>
```

## What cannot be a start

The update runs the init of the version that the project is on.

- A version whose init no longer builds or runs cannot be a start: its pinned Go can no longer be downloaded, or its init fails on the arguments. The command stops and says which.
- A version that the command cannot find cannot be a start either: the record names a commit that the template does not have, and a tree that no commit of the template has, because the files changed before `make init` ran. Name the version with `FROM=<tag or commit>`.

Where the start cannot run, name a later version that can with `FROM`.
The changes of the template between the real start and that version then look like changes of the project: the update keeps them, or leaves conflicts there, and does not bring those files up to date.
Compare those files with the template by hand.

## Who owns which path

The table is an agreement, which no check holds (TPL-0029).
A project that changes many files of the template gets many conflicts.

| Owner | Paths | What an update does |
|---|---|---|
| The template | `tools/`, `make/`, `.claude/hooks/`, `.github/`, `infra/modules/`, `backend/internal/platform/`, and the records in `docs/adr/template/` | Takes the changes of the template. A project changes these only for a reason that it writes down, and sends what it had to change as feedback (TPL-0027). |
| The project | Its bounded contexts in `backend/`, `frontend/`, `contracts/`, and `docs/contexts/`, its own decision records, and `infra/live/*/env.hcl` | Leaves them alone, unless the template adds a file of the same name. |
| Both | `Makefile`, `mise.toml`, `package.json`, `AGENTS.md`, `README.md`, the guides in `docs/guides/`, the skills in `.claude/skills/`, and the units in `infra/live/_units/` | Merges both changes. An update can end in a conflict here. |

`.template-origin.toml` belongs to the update:

| Line | Meaning | Written by |
|---|---|---|
| `url` | The repository of the template, where the update fetches from | `make init`, and each update |
| `version` | The last release at `commit`, where the template had one | `make init`, and each update |
| `commit`, `tree`, `date` | The commit of the template that the repository is on, its tree, and its day. Before the first update of a repository that GitHub created, `commit` is the first commit of the repository | `make init`, and each update |
| `[init]` | The arguments of `make init`: `module`, `name`, and `keep-samples` | `make init`, and an update that was given them |
| `[starter]` `commit` | The commit that the starter files name, which holds the samples | `make init` where it removed the samples, and each update keeps it |

Feedback on the template names the lines before the tables, and leaves the tables out: they name the project.
