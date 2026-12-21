---
name: template-feedback
description: Report to the template, as an issue in its repository, where one of its guides, skills, checks, or starter files failed this project. Use when a document of the template says something that is not true here, when a guide or a skill lacks a step, when a check or a command of the template fails without a fault of the project, or when the user asks to send feedback on the template.
---

# Send feedback on the template

Follow `docs/guides/template-feedback.md`. It says what counts as feedback, what a report holds, and what the template does with it; this skill adds the steps of an agent.

## Rules

- You draft the report, and a person sends it. The repository of the template is public and belongs to someone else: show the person the whole draft, and send it only on their word in this conversation. In a trial that the maintainers of the template run, they say before the trial whether its reports are sent.
- Leave out what belongs to the project alone: the names, the code, and the data of its business. Use the names of the template, or placeholders such as `<context>`.
- One finding, one report.
- Report what you saw. Whether the template is at fault is for the template to check, on its own copy, and not for you to prove: do not hold a report back because you are unsure, and do not strengthen it either.
- Do not repair a file of the template in the project to make the finding go away, unless the task cannot go on otherwise. If you changed one, the report says which and how.

## Steps

1. Note the finding when you meet it, before you work around it: the file and the line, what it says or does, what you saw with the command and its output, what you did next, and the minutes it cost.
2. Read the version of the template from `.template-origin.toml` at the root: its lines `url`, `commit`, `tree`, and `date`, and `version` where the file has it. Leave out its tables, `[init]` and `[starter]`: they name the project. Without that file, `make init` ran before the template wrote the file, or has not run, or the repository is the template itself: take the commit on which `make init` ran, or `HEAD` where it has not run, and print its three lines with `git show --no-patch --format='commit = "%H"%ntree = "%T"%ndate = "%cs"' <commit>`. The `url` is then that of the template.
3. Make sure that the finding is about the template: the file is as the template wrote it. `git diff <commit> -- <file>` shows what the project changed since; where the repository does not hold `commit`, as after `make template-update`, fetch it first with `git fetch --no-tags <url> <commit>`; a change that `make init` made, such as a new name, does not count. If the project changed the file in a way that matters, the report says so.
4. Look for a report of the same finding: `gh issue list --repo <owner>/<name> --state all --search "<words of the finding>"`, with the owner and the name from `url`. If there is one, draft a comment for it instead of a new report.
5. Write the report into a file outside the repository, from the outline under "The report" below. Keep its headings as they are: the form of the template has the same parts. Fill in every part; write "none" where there is nothing to say.
6. Show the person the draft. On their word, send it, and give them the address that the command prints:

   ```sh
   gh issue create --repo <owner>/<name> --title "feedback: <the finding in one line>" --body-file <file>
   ```

7. Go on with the task.

## The report

The parts of the form `.github/ISSUE_TEMPLATE/template-feedback.yml` of the template, in its order. A comment says what a part holds; replace it with the content.

````markdown
### Version of the template

```toml
url = ""
commit = ""
tree = ""
date = ""
```

### The sample contexts

<!-- One of: make init removed them / make init kept them (KEEP_SAMPLES=1) / make init has not run -->

### Kind of finding

<!-- One of: A document or a comment says something that is not true / A step is missing from a guide or a skill / A check or a command fails without a fault of the project / A model is hard to find or does not fit / Something else -->

### What you were doing

<!-- The guide, the skill, or the command that you followed, with its step. -->

### Where the template is wrong

<!-- The file of the template and the line, if the finding has one place. -->

### What the template says or does

<!-- The sentence of the document, or the command and what it printed. -->

### What you found instead

<!-- What is true in the repository, and how you saw it. -->

### How you went on

<!-- What you did to get past it, or that you could not. -->

### What it cost

<!-- Roughly, in minutes. -->

### Who wrote this report

<!-- One of: A person / A coding agent, and a person read it before it was sent / A coding agent in a trial of the template -->
````
