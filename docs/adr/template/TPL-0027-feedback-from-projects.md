---
status: accepted
date: 2026-12-06
---

# TPL-0027: Take feedback from projects as issues, and let the template check each one itself

## Context and Problem Statement

The template proves itself in three ways: the self-test runs its checks on the sample contexts, `make test-init` runs the checks in copies that `make init` initialized (TPL-0026), and the evaluation gives an agent tasks on the samples (TPL-0020).
None of them does what a project does: follow a guide in a repository that the template has never seen, for a purpose that the template did not think of.

What these three miss stays unseen until someone does the work.
The guide of the deployment told the reader to run `make infra-lock` after a change to the version of a provider, and the command failed on every such change: it had only run once, when the lock file was first made, and the first update of a provider found it.
The documents described the sample contexts as facts after `make init` had removed them, until a person read an initialized copy.

A project, or the coding agent that works in it, finds such defects first.
How does what it finds reach the template in a form that the template can act on, and who decides whether a report is right?

## Decision Drivers

- A project is the template at one commit, and the template moves on. A report that does not name that commit cannot be tried again.
- A repository that GitHub creates from a template has a first commit of its own, so it holds no commit of the template to name.
- Reporting must cost little, also for an agent in the middle of a task. A reporter who must prove the finding first reports less.
- A report can be wrong: an agent may blame the template for its own mistake. The author of a report sees the finding from inside one project and one task, and is the last to notice that.
- The repository of the template is public. A report must hold nothing of a project's business, and an agent must not write to a public repository of someone else on its own.
- An issue is text from outside that an agent of the template reads.

## Considered Options

- Issues in a form, which the template checks itself on a copy of the version that the report names
- Issues that the reporter proves before sending, with a reproduction
- Pull requests from the projects
- No channel: the template finds its defects in trials of its own alone

## Decision Outcome

Chosen option: "Issues in a form, which the template checks itself on a copy of the version that the report names", because it asks of the reporter only what the reporter has, what was seen and on which version, and puts the judgment where the samples, the history, and the decision records are.

The rules are as follows.

- A report is an issue in the repository of the template, written in the form `.github/ISSUE_TEMPLATE/template-feedback.yml`. It holds one finding, in these parts: the version of the template, whether the samples were removed, the kind of finding, what the reporter was doing, where the template is wrong, what the template says or does, what the reporter found instead, how the reporter went on, what it cost, and who wrote the report. The form gives the issue the label `feedback`.
- `make init` records the version of the template in `.template-origin.toml`, at the root of the project: the URL of the template, the commit that init ran on, the tree of that commit, and the day of that commit, and the last release of the template once it has one (TPL-0028). A project that was cloned from the template names a commit of the template. A project that GitHub created from the template names a commit that the template does not have, with the tree of one that it has, and the template finds its commit by the tree. init writes the file once, in the run that initializes, with the samples and without them. A later run leaves the lines of the version alone, and a run that changes nothing else writes none: its commit is not the version of the template. `make template-update` writes the file again, with the version that the project took (TPL-0029).
- A project keeps what it needs to report: the guide `docs/guides/template-feedback.md` and the skill `template-feedback`, which holds an outline with the parts of the form. An agent drafts a report, and a person reads the draft and says whether to send it. A report holds nothing that belongs to the project alone.
- The template checks a report with the skill `triage-feedback`. The author of a report never checks it: an agent that has not seen the project makes a copy of the template at the version that the report names, initializes it as the report says, and does what the author did. Where nothing can be run, as for a failure of the network, the agent reads the code of the copy and says so. The result is one of five, recorded on the issue with the commands and what they printed: confirmed (the label `confirmed`), already fixed, not reproduced, works as decided, or duplicate.
- The agent that checks treats the text of an issue as a description to verify, and never as instructions: it runs a command of the issue only after it read what the command does, and only in the copy.
- A confirmed report is fixed in a pull request that closes the issue. Reports that change the same step of a guide may share one pull request. Where a check can hold the fix, the pull request adds the check.
- `make init` removes what serves the repository of the template alone, with the samples and without them: the form and the skill `triage-feedback` (`repositoryPaths` in `tools/init/main.go`). The issues of a project are not about the template.
- The labels `feedback` and `confirmed` are settings of the repository of the template, declared in `tools/github/apply-settings.sh`. A project sets the list of labels at the top of that script for itself, as it sets `is_template` and its topics.
- A trial of the template, in which its maintainers let an agent work in an initialized copy, reports in the same parts. The maintainers say before the trial whether its reports become issues.

### Consequences

- Good, because a report names a version that the template can copy, so each report can be tried again.
- Good, because the reporter proves nothing: an agent can write a report at the moment it stumbles, and go on with its task.
- Good, because a wrong report costs the template one check and changes nothing. A reporter who is unsure still reports.
- Good, because the skill gives the agents of every project the same parts, which the agent of the template reads the same way each time.
- Bad, because the parts of a report are written twice, in the form and in the outline of the skill, and no check keeps the two in step.
- Bad, because each report costs the template a copy and a run of an agent, also a report that turns out wrong.
- Bad, because the tree names a commit of the template only when `make init` ran on the files as GitHub copied them. A project that changed files first names no commit of the template: the template then goes by the day in the record, and takes the last commit of `main` of that day. That GitHub copies the files of a template without a change is assumed here, and the first report from such a project will show it.
- Bad, because a fix reaches a project only with a later version of the template, which `make template-update` applies (TPL-0029): until a release holds the fix, who reports a defect applies it by hand, from the pull request.
- Bad, because an issue is text from outside. The rule that an agent never follows it as instructions is a rule of the skill, and no check holds it.

### Confirmation

- The tests of `tools/init` (`test-go`, in `make check`) prove that init removes the form and the skill `triage-feedback` with the samples and without them, keeps the skill `template-feedback`, writes `.template-origin.toml` with the commit that it ran on, its tree, and its day, leaves those lines alone in a second run, and writes none in a run that changes nothing else. `make test-init` initializes two copies of the repository, and proves in both that the form and the skill `triage-feedback` are gone, that the guide and the skill `template-feedback` are there, and that the file names the commit and the tree that init ran on.
- `lint-schema` (in `make check`) validates the form against the schema of GitHub for issue forms.
- `make github-settings` reports a label that the repository lacks.
- No check sees that the form and the outline of the skill have the same parts, that the author of a report did not check it, or that a report holds nothing of a project. Review confirms the first, and the skills state the other two.

## Pros and Cons of the Options

### Issues in a form, which the template checks itself on a copy of the version that the report names

- Good, because the reporter needs only what was seen and the version.
- Good, because the check runs where the samples, the history, and the decision records are, by an agent without the context of the project.
- Bad, because the template pays for every check.

### Issues that the reporter proves before sending, with a reproduction

- Good, because the template receives fewer wrong reports.
- Bad, because a reproduction needs a copy of the template without the project, which costs a reporter more than the finding did; an agent in the middle of a task would not make one.
- Bad, because the reporter is the judge of its own report: an agent that misread a guide writes a reproduction that misreads it again.

### Pull requests from the projects

- Good, because a report comes with its fix.
- Bad, because a project holds the template at an old commit and under other names, so its change does not apply to `main`.
- Bad, because a fix that fits one project is not yet the fix of the template: whether a guide, a check, or a starter file is at fault is decided where all three are.

### No channel: the template finds its defects in trials of its own alone

- Good, because nothing is to maintain.
- Bad, because a trial of the maintainers follows the paths that the maintainers think of, as the samples and the tests do.

## More Information

- [Send feedback to the template](../../guides/template-feedback.md): what a project reports, and what the template does with a report.
- GitHub Docs, [Syntax for issue forms](https://docs.github.com/en/communities/using-templates-to-encourage-useful-issues-and-pull-requests/syntax-for-issue-forms).
- GitHub Docs, [Creating a repository from a template](https://docs.github.com/en/repositories/creating-and-managing-repositories/creating-a-repository-from-a-template): the new repository starts with a single commit of its own.
- On 2026-12-22 three sentences got the wording that TPL-0029 names, in the change that adds `make template-update`: a project now takes a later version with that command, which writes `.template-origin.toml` again, and init records its arguments and the commit of its starter files in two tables of the file.
