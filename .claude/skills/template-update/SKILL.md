---
name: template-update
description: Take a later version of the template into this project with make template-update, resolve the conflicts that it leaves, write the lockfiles and the generated files again, and prepare one commit. Use when the user asks to update from the template or to take a release of it, or when a release of the template has a fix that the project needs.
---

# Take a later version of the template

Follow `docs/guides/template-update.md`. It says what the command does with each file, how to resolve a conflict, and what to run afterwards; this skill adds the steps of an agent.

## Rules

- Take the template only with `make template-update`. Do not copy its files by hand: the update merges, and a copy overwrites what the project changed.
- Never resolve a conflict by taking one side of a file wholesale, unless the guide says so for the kind of file: a lockfile or a generated file takes the side of the template and is written again by its tool. In any other file, keep what the project changed and add what the template changed; where you cannot tell what the project needs, stop and ask.
- The command commits nothing, and neither do you until `make check` passes. Do not push.
- `git reset --hard` undoes the update, and also every change since `HEAD`: run it only to undo the update, on the person's word.

## Steps

1. Check that the working tree is clean: `git status --short` prints nothing. If it does not, ask the person to commit or stash; do not do it for them.
2. Read the version in `.template-origin.toml` and the version to take. Read the entries of `CHANGELOG.md` in the template between the two, and note each breaking change and what it asks the project to do.
3. Run the dry run, and show the person what it prints: `make template-update VERSION=<tag> DRY_RUN=1`. Where it says that the record names no arguments of init, ask the person for the module path, the name, and whether the samples were kept, as they gave them to `make init`; do not guess them from the files.
4. Run the update: `make template-update VERSION=<tag>`, with the same arguments. It exits with 1 when it left conflicts; that is no failure.
5. Resolve each conflict that it names, one file at a time, by the rules above and the table of owners in the guide. After each file, run `git add <file>`, or `git rm <file>` where the file should be gone. Write down each conflict and how you resolved it.
6. For each lockfile and generated file that the command named, run the command of the guide, then `git add` the file.
7. Run `make setup`, `make gen`, and `make check`. Fix what `make check` reports in the files of the project; where a check of the template fails without a fault of the project, stop, and offer a report with the skill `template-feedback`.
8. Show the person the list of conflicts and how you resolved them, and the breaking changes that you handled. On their word, commit: `git commit --message "chore: take the template at <version>"`.
