---
status: accepted
date: 2026-12-09
---

# TPL-0029: A project takes a later version of the template as a diff between two initialized copies

## Context and Problem Statement

A project made from the template cannot take a later version of it.
TPL-0027 and TPL-0028 say so and accept it: a project reads the release notes and takes a fix by hand.

`make init` is why a change of the template does not apply to a project as it is: init replaces the module path in more than a hundred files, cuts the regions of the samples out of some thirty, and puts starter files in the place of others (TPL-0026).
`.template-origin.toml` records the version that a project started from, and nothing uses it.

What a project carries as its own files is most of the value of the template: the checks and the tools in `tools/`, the make targets, the scripts, the hooks and the skills of the agent harness, the workflows, and the Terraform modules.
The fixes land there too, as most of those of the first release did.
A team that cannot follow them by hand stays on an old version, or removes the checks that fail.

How does a project take a later version of the template?

## Decision Drivers

- The files of the template are of many kinds: Go, shell, make, jq, YAML of workflows, Terraform, Markdown. A way that serves one kind leaves the others to the hand.
- A project changes some of these files, and must not lose its changes without seeing so.
- The maintainers are few. A way that needs a second repository, a registry, or a release of each part would not be kept up.
- init reads the tracked files, the commit, and its arguments, so the same input gives the same result. Its test runs it on copies of the repository.
- Whether an update works must be proven by a check, as the rest of the template is, and not by a sentence in a guide.
- A project that is on an old version must still be able to move: the way must not need something that only a new project has.

## Considered Options

- Take changes by hand, from the release notes
- Make the checks and the tools parts with a version, which a project pins and Renovate raises
- A command that applies the diff between two initialized copies of the template
- Merge the branch `main` of the template into the project with Git

## Decision Outcome

Chosen option: "A command that applies the diff between two initialized copies of the template", because it serves every kind of file with the one mechanism that the template already has and tests, and moves no file.

The rules are as follows.

- `make init` records in `.template-origin.toml` what it was called with, next to the version: the module path, the name of the project, and whether the samples were kept.
- `make template-update VERSION=<tag>` does the following.
  1. It fetches the template at the commit that `.template-origin.toml` names and at the tag, into two directories outside the working tree.
  2. It runs init in each, with the recorded arguments, and each with the init of its own version.
  3. It applies the diff between the two results to the project as a three-way merge. A file that the project did not change takes the new content; a file that both changed is left with the markers of the conflict, and the command names it.
  4. It writes the new version, commit, and tree into `.template-origin.toml`.
- The command commits nothing. A person or an agent resolves the conflicts, runs `make check`, and opens a pull request, as for any other change.
- A project whose `.template-origin.toml` has no arguments, because its init was older than this record, passes them to the command once.
- `docs/guides/` has a guide for the update, and it holds the table of who owns which path:
  - The template owns `tools/`, `make/`, `.claude/hooks/`, `.github/`, `infra/modules/`, `backend/internal/platform/`, and the records in `docs/adr/template/`. A project changes them only for a reason that it writes down, and sends what it had to change as feedback (TPL-0027).
  - The project owns its bounded contexts in `backend/`, `frontend/`, `contracts/`, and `docs/contexts/`, its own decision records, and `infra/live/*/env.hcl`.
  - Both change `Makefile`, `mise.toml`, `package.json`, `AGENTS.md`, `README.md`, the guides in `docs/guides/`, the skills in `.claude/skills/`, and the units in `infra/live/_units/`. An update can end in a conflict there.
- A breaking change (TPL-0028) is from now on a change after which `make check` fails in a project until the project changes a file that it owns, or after which a decision record no longer holds. A change that the command applies and that needs no such work is no breaking change, however many files of the template it touches.
- This record replaces two sentences: "Nothing updates a project from the template" in TPL-0027 and TPL-0028, and the meaning of a breaking change in TPL-0028. Both records get the new wording in the change that adds the command; until then a project takes changes by hand, as before.
- The command opens no pull request by itself, and nothing runs it on a schedule. That can follow when projects have used the command.

### Consequences

- Good, because one command serves every kind of file, and a fix of a check reaches a project without a person who copies it.
- Good, because no file moves: the guides, the skills, and the records of the evaluation stay true.
- Good, because a change of the project is never overwritten: it merges, or it shows as a conflict.
- Good, because the update is proven with each change of the template (see below), so a release that cannot be taken is found before it is made.
- Bad, because the table of owners is an agreement that no check holds. A project that changes many files of the template gets many conflicts.
- Bad, because a wide step, over many releases, can end in conflicts that are hard to resolve. The guide says to take each release when it comes.
- Bad, because the update needs the init of the old version to run again, with the tools that the old version pinned. A version whose tools can no longer be installed cannot be the start of an update.
- Bad, because the tools do not show as dependencies with a version: Renovate cannot raise them, and a project learns of a release from the notes alone.
- Bad, because init must stay the same for the same input. A step of init that reads the clock or the network would make a diff that no one wrote.

### Confirmation

- `test-go` (in `make check`) proves, in the tests of `tools/init`, that init writes its arguments into `.template-origin.toml`.
- A test of the update runs in CI with the slow checks: it initializes a copy of the last release, applies the update to `HEAD` there, and runs `make check` in the result. It also proves that a file that the copy changed comes out as a conflict and is not overwritten.
- The self-test has a case for the test, as for every check target.
- No check sees that a project left the files of the template alone, or that a change was marked as breaking. Review confirms both.

## Pros and Cons of the Options

### Take changes by hand, from the release notes

- Good, because nothing is to build.
- Bad, because the files that change most are those that a project understands least: some nineteen thousand lines of checks and tools.
- Bad, because a project that falls behind has no way back but to read every release.

### Make the checks and the tools parts with a version, which a project pins and Renovate raises

- Good, because a version of a tool is a line in `tools/go.mod` or `mise.toml`, and Renovate (TPL-0025) raises it as it raises any other.
- Good, because a project cannot change such a part by accident.
- Bad, because it serves the Go tools alone. The make targets, the scripts, the hooks, the skills, and the workflows are files of the project in any case.
- Bad, because the tools would move out of the repository or behind tags of their own, and every guide and check that names their path changes with them.
- Bad, because a project could no longer read a check, or correct it, in its own repository.

### A command that applies the diff between two initialized copies of the template

- Good, because init already turns the template into the form of a project, and its test already proves what it leaves.
- Good, because it needs no second repository and no registry.
- Bad, because conflicts are possible, and resolving them needs someone who knows both sides.

### Merge the branch `main` of the template into the project with Git

- Good, because Git does all of it.
- Bad, because a repository made from a template on GitHub shares no history with it.
- Bad, because init changed more than a hundred files, so the first merge is a conflict in each of them, and the samples come back with every merge.

## More Information

- TPL-0026: what `make init` removes and replaces.
- TPL-0027 and TPL-0028: feedback from projects, and what a version means.
- [Cruft](https://cruft.github.io/cruft/) and [Copier](https://copier.readthedocs.io/): two tools that update a project from its template in this way.
- On 2026-12-22 the command was built (`tools/scripts/template-update.sh`, `docs/guides/template-update.md`), and TPL-0027 and TPL-0028 got their new wording. What the build made more exact: The start of an update is the commit of `.template-origin.toml` where the template has it. A project that GitHub created names a commit of its own there, so the command finds the commit of the template by the tag of the recorded version or by the recorded tree, and takes it as an argument where neither is found. The init of the old version needs only the Go that the old version pinned, not its other tools: init imports the standard library alone, and a test holds that. init writes the commit that it ran on into the starter files, and the translations of those files name a hash of their English text; the file of origin records that commit in a table of its own, and the command puts it into both copies, or every project would get a conflict there. The command refuses a working tree with changes that are not committed, so that `git reset --hard` undoes an update. A project on version 0.2.0 or earlier has no such target, and runs the script of the version that it takes once, with the arguments of its init. The update from version 0.2.0 to the commit of that day took 408 paths in a copy that changed nothing, without a conflict, and `make check` passed in the result.
