---
status: accepted
date: 2026-12-06
---

# TPL-0028: Release the template from Conventional Commits, when a round of feedback closes

## Context and Problem Statement

The repository has had the means of a release since its first milestone: commit subjects are Conventional Commits, CI checks the title of every pull request, and `.github/workflows/release.yml` runs release-please, which keeps a release pull request open with the next version and `CHANGELOG.md`.
No record says what a release of the template is, what must be true before one, or when one happens, and the template has no release yet.

A release of a template is not a release of a library.
A project is the template at one commit (TPL-0027), and takes a later version with `make template-update`, which applies the diff between the two versions (TPL-0029).
A version therefore tells a project two things, where it started and what has changed since, and it tells a reader who is about to start how much of the template has been proven.

What does a version of the template mean, what must hold before a release, when does one happen, and who makes it?

## Decision Drivers

- A report of feedback names a commit and its tree (TPL-0027). That identifies a version exactly and reads badly: a person compares versions by number and by release notes.
- The maintainers are few, and most changes come from coding agents. A release that needs work beyond a decision would not happen.
- Agents merge pull requests in this repository once CI passes. A release speaks to everyone who uses the template, so it must not happen as a side effect of such a merge.
- Parts of the template are not proven where they will run: the infrastructure has never been applied to AWS, and the evaluation of the agent harness is a first look. A version number must not claim more than that.
- The template changes in bursts: a trial or a project sends several reports, and their fixes arrive within days. A release in the middle of a burst names a state that the next fix replaces.
- A project made from the template inherits the release workflow, and has its own reasons for a release.

## Considered Options

- Releases from Conventional Commits, which a maintainer makes when a round of feedback closes or a decision changes
- A release with every merge to `main`
- Releases on a calendar
- No releases: a commit is the only version

## Decision Outcome

Chosen option: "Releases from Conventional Commits, which a maintainer makes when a round of feedback closes or a decision changes", because the version and the notes cost nothing to write, and the moment of a release stays a decision of a person about a state that is worth naming.

The rules are as follows.

- A version of the template is `<major>.<minor>.<patch>`, with the tag `v<version>`. release-please chooses it from the subjects of the commits on `main` since the last release, and writes `CHANGELOG.md` from them. The subject of a commit on `main` is the title of its pull request, which CI checks whenever the commits of the pull request change (`lint-pr-title`).
- The type of a change says what the change is to a project that was made from an earlier version:
  - `fix` raises the patch: a guide, a skill, a check, a starter file, or a script did not do what the template says, and now does.
  - `feat` raises the minor: the template can do or check something that it could not.
  - A breaking change, marked with `!` or with `BREAKING CHANGE:`, raises the major: a decision record was superseded or reversed, or `make check` fails in a project after `make template-update` until the project changes a file that it owns (TPL-0029). A change that the command applies and that needs no such work is no breaking change, however many files of the template it touches. Before version 1.0.0 it raises the minor.
  - `perf`, `revert`, `build`, `ci`, and `docs` raise the patch as `fix` does, and appear in the notes. `refactor`, `test`, `style`, and `chore` appear in no notes, and changes of these types alone make no release.
- A release needs two things. The last run of CI on `main` passed, and so did the checks of the release pull request: the ruleset of `main` requires the checks of each pull request, and not of what the pull requests make together. And no report of feedback waits: every open issue with the label `feedback` has a result of the check (TPL-0027), and none has the label `confirmed`.
- A release has no date. A maintainer makes one when a round of feedback has closed, which means that the reports of a trial or of a project are all checked and the confirmed ones fixed; or when a decision record was added, superseded, or reversed. Between such moments the release pull request stays open and collects changes.
- A release is a decision of a person. A person merges the release pull request, or asks an agent to: an agent merges that pull request, creates a release, or pushes a tag only when a person asked for that release. The hook `.claude/hooks/guard-bash.sh` does not leave this to the agent: before such a command runs, Claude Code asks the person to approve it.
- Version 1.0.0 needs two more things: the environment stg was applied to AWS and one deployment ran there from `.github/workflows/deploy.yml`, and a project that is no trial of the maintainers sent feedback that went through the checks of TPL-0027. Until then the versions are 0.x, and `README.md` says what is not proven. A maintainer reaches 1.0.0 with a commit whose message ends with the footer `Release-As: 1.0.0`, which release-please follows; the setting that keeps a breaking change at a minor version stays as it is.
- Fixes go into `main` and the next release. No branch keeps an older release alive (`SECURITY.md`).
- `make init` records the release in `.template-origin.toml`, as `version`: the last release of the template at the commit that init ran on, read from the manifest of release-please. The line is left out before the first release, and in a repository that init has initialized before, whose manifest names the releases of the project. The commit of that file stays the exact version, because `main` moves on after a release.
- A project inherits the workflow and the configuration of release-please. `make init` resets its version to 0.0.0 and empties its `CHANGELOG.md` (TPL-0026). What a release of the project needs, and when it happens, is the project's to decide in a record of its own.

### Consequences

- Good, because a release costs one merge: the version, the tag, and the notes follow from commits that are already written.
- Good, because a project reads in the release notes what changed since the version in its `.template-origin.toml`, and takes the release with `make template-update` (TPL-0029).
- Good, because a released version names a state without a known defect: every confirmed report is fixed before it.
- Good, because 0.x says plainly that the infrastructure has not run on AWS.
- Bad, because the type of a commit decides the version, and the type is chosen when the pull request is written, mostly by an agent. A `fix` that a project cannot take over without work goes out as a patch unless a reviewer notices.
- Bad, because what a release needs, and the moment of a release, are rules for a person. No check holds them.
- Bad, because the hook knows `gh pr merge`, `gh release create`, and a push of a tag, in Claude Code. A call of the API of GitHub goes past it, and so does another agent: the hook guards against a mistake, and is no lock.
- Bad, because CI checks the title of a pull request when its commits change, and not when someone edits the title alone or changes it in the dialog of the merge. release-please leaves out a commit whose subject it cannot read.
- Bad, because the release workflow needs a GitHub App that a maintainer sets up by hand (`docs/guides/github-settings.md`). Until then the template has no release, and this record describes what will happen.
- Bad, because a project that started between two releases is on neither: its version line names the earlier one, and only the commit tells what it has.

### Confirmation

- `lint-pr-title` in CI and the hook `commit-msg` (both tested by `test-commit-msg`) hold the form of the subjects that release-please reads. CI checks the title as it is when the job runs. A change of the title alone starts no run: after a correction the failed job is run again, and a title that is changed after the last run is not checked.
- The tests of `tools/init` (`test-go`, in `make check`) prove that init writes the release of the manifest into `.template-origin.toml`, and writes no such line where the manifest is missing, has no release, or belongs to a project: one that holds the 0.0.0 that init wrote, or one in a repository without the files that serve the template alone.
- `make github-settings` reports whether the variable and the secret of the release App exist.
- `test-hooks` (in `make check`) proves that the guard makes Claude Code ask before the release pull request is merged, a release is created, or a tag is pushed, and that it lets the merge of another pull request through.
- No check sees that no report waits at a release, or that a breaking change is marked as one. Review of the release pull request confirms both.

## Pros and Cons of the Options

### Releases from Conventional Commits, which a maintainer makes when a round of feedback closes or a decision changes

- Good, because nothing is written twice: the notes come from the commits.
- Good, because a release names a state that someone chose.
- Bad, because the moment depends on a person who remembers to look at the release pull request.

### A release with every merge to `main`

- Good, because it needs no decision, and every commit of `main` has a number.
- Bad, because a round of feedback makes ten releases in a day, and none of them names a state that a project would choose to start from.
- Bad, because an agent that merges a pull request would release, which is what the drivers rule out.

### Releases on a calendar

- Good, because readers know when to look.
- Bad, because the template changes in bursts: a date falls into the middle of a round, or into weeks without a change.

### No releases: a commit is the only version

- Good, because nothing is to maintain, and a report already names its commit.
- Bad, because a project cannot tell from two hashes how far apart they are, and nothing collects what changed between them.
- Bad, because nothing marks the day on which the template is proven on AWS.

## More Information

- [Configure the repository on GitHub](../../guides/github-settings.md): the release App and the environment `release`.
- [Semantic Versioning 2.0.0](https://semver.org/).
- [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/).
- [release-please](https://github.com/googleapis/release-please): the manifest and the release pull request.
- Until 2026-12-19 `lint-pr-title` read the title from the event of the run, the title of the time when the commits of the pull request last changed, so a corrected title passed only after the pull request was closed and opened again. It now asks GitHub for the title.
- On 2026-12-22 three sentences got the wording that TPL-0029 names, in the change that adds `make template-update`: how a project takes a later version, and what a breaking change is.
