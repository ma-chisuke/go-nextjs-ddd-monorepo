# Send feedback to the template

A project that was made from the template uses its guides, skills, checks, and starter files in ways that the template never tried.
The template proves itself on its own sample contexts and on the copies that its tests initialize, so a project is the first to see what those miss.
This guide tells you when to report such a finding to the template, what a report holds, how to send it, and what the template does with it.

## What to report

Report what cost you time because the template was wrong or silent:

- A document or a comment says something that is not true in your repository, such as a file, a command, or a section that does not exist.
- A guide or a skill lacks a step that turned out to be needed.
- A check or a command of the template fails without a fault of your project.
- A model that a guide names is hard to find, or does not fit what the guide uses it for.

These are no feedback on the template:

- A question on how to build your product.
- A decision of the template that you do not want. Decide otherwise in a record of your own, which supersedes the record of the template (TPL-0001).
- A defect of a tool that the template pins. Report it to the tool, and to the template only when the version that the template pins, or the way the template uses the tool, is the cause.

When you are not sure, report. A report says what you saw, and the template checks it; you need not prove it.

## What a report holds

| Part | Content |
|---|---|
| Version of the template | The lines of `.template-origin.toml` before its tables: `url`, `commit`, `tree`, and `date`, and `version` where the file has it |
| The sample contexts | Whether `make init` removed them, kept them, or has not run |
| Kind of finding | One of the four kinds above, or something else |
| What you were doing | The guide, the skill, or the command that you followed, with its step |
| Where the template is wrong | The file of the template and the line |
| What the template says or does | The sentence, or the command and what it printed |
| What you found instead | What is true in your repository, and how you saw it |
| How you went on | What you did to get past it, or that you could not |
| What it cost | Minutes, roughly |
| Who wrote the report | A person, a coding agent whose draft a person read, or a coding agent in a trial of the template |

One report holds one finding.

`make init` writes `.template-origin.toml` at the root of the repository, and `make template-update` writes it again with each version that the repository takes ([guide](template-update.md)).
The file names the repository of the template, the commit that `make init` or the last update took, the tree of that commit, and its day.
Its tables hold the arguments of `make init`, which name your project: a report leaves them out.
Once the template has a release, the file also names the last one at that commit, as `version` (TPL-0028). The commit stays the exact version, because the template changes between releases.
A repository that GitHub creates from a template starts with a commit of its own, which the template has never seen, and with the files of one commit of the template; until its first update, the file names that commit of its own.
The tree is the hash of those files, so the template finds its own commit by it.
Where the files changed before `make init` ran, the tree matches no commit, and the template goes by the day.
Without the file, a report names the commit on which `make init` ran: `git show --no-patch --format='commit = "%H"%ntree = "%T"%ndate = "%cs"' <commit>` prints its three lines.

## What to leave out

The repository of the template is public.
A report holds nothing that belongs to your project alone: no name, no code, and no data of your business.
Describe the finding with the names of the template, or with placeholders such as `<context>`.

## Send the report

Before you write, search the issues of the template for the same finding, and add to that issue if there is one.

- A person opens a new issue in the repository that `url` names, and chooses the form "Feedback on the template".
- A coding agent uses the skill `template-feedback`. It drafts the report with the same parts, and a person reads the draft and says whether to send it: an agent does not write to a public repository of someone else on its own.

## What the template does with a report

The author of a report does not judge it.
An agent of the template that has not seen the project makes a copy of the template at the version that the report names, initializes it as the report says, and does what the author did.
The template keeps the steps of that check in a skill of its own, `triage-feedback`, which `make init` removes from a project.

The check ends in one of five results, written on the issue with the commands and what they printed:

| Result | Meaning |
|---|---|
| Confirmed | The copy shows what the report says, and the template still has the defect |
| Already fixed | The copy shows it, and a later commit of the template does not |
| Not reproduced | The copy does not show it; the template asks for what is missing |
| Works as decided | The template does what one of its decision records decides; the answer cites the record |
| Duplicate | Another issue reports the same |

A confirmed report is fixed in a pull request that closes the issue.
Where a check can hold the fix, the pull request adds the check, so that the template notices the same defect by itself the next time.

A project takes a fix with the next release, through `make template-update` ([guide](template-update.md)).
