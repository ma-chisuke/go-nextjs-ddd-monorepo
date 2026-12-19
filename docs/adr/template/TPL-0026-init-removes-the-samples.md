---
status: accepted
date: 2026-11-30
---

# TPL-0026: Let `make init` remove the sample contexts, and test what it leaves

## Context and Problem Statement

The template ships a sample system for booking rooms, with three bounded contexts: Facility, Reservation, and Notification.
The samples show every part of the template at work, from an API document to a mail, and every check runs on them.
A team that creates a repository from the template builds another product, and does not want them.

Until November 2026, `make init` replaced only the module path and the project name, and a team removed the samples by hand.
They are about two hundred files, and parts of files that the rest of the template needs too, such as the list of contexts in `infra/live/system.hcl`, the home page, and the map in `ARCHITECTURE.md`.
A copy of the template without the sample directories failed five fast checks: links into removed documents, a list of contexts without their commands, a test that read a contract of Reservation, files of the frontend that nothing imported any more, and a home page that imported a removed feature.
Whoever removes the samples by hand finds such failures one at a time, and the next change to the samples can break the removal again without anyone noticing.

How does a team get a repository without the samples whose checks pass, and how does the template keep that true while the samples change?

## Decision Drivers

- After `make init`, `make check` and `make check-all` pass in the initialized repository, and its local system starts, without a step by hand.
- A team that wants to keep the samples, to learn from them, can.
- What belongs to the samples is stated where it is, so that a change to a sample part sees it.
- A change to the samples that breaks `make init` fails a check of the template.
- After `make init`, the documents describe the repository that is left, and say where the samples can still be read.
- The files of the template stay what they are: before init, a file that init changes is still a valid file of its kind, and the checks of the template read it.

## Considered Options

- init removes the samples by default, through a list of paths, marked regions, and starter files, and `make test-init` proves the result
- A template without samples, and the samples in another repository
- A list of the sample paths in a guide, for removal by hand
- Patches that init applies to the shared files

## Decision Outcome

Chosen option: "init removes the samples by default, through a list of paths, marked regions, and starter files, and `make test-init` proves the result", because one command leaves a repository whose checks pass, the samples stay where every check runs on them, and a check of the template fails when the samples and init drift apart.

The rules are as follows.

- `make init MODULE=<module> NAME=<name>` removes the samples. With `KEEP_SAMPLES=1`, it keeps them, and replaces the names and resets the changelog, as before. In both cases it removes what serves the repository of the template alone, and records the version of the template that the project was made from (TPL-0027).
- init removes the samples in three operations (`tools/init/main.go`):
  1. It removes the paths that belong to the samples alone: the list `sampleDirectories`, and the pages of `docs/problems/` whose problem only a sample context answers with (`sampleProblems`). A page stays when a package of `backend/internal/platform/` answers with its problem. A directory that the removal leaves empty goes too.
     It also removes what proves the template on the samples, and has nothing to prove without them (`templatePaths`): the self-test of the checks (`tools/selftest/`, `make/selftest.mk`), whose cases use the sample contexts as fixtures, and the tasks of the evaluation of the harness with the records of their runs (`evals/tasks/`, `evals/results/`). The machinery of the evaluation stays, and `make test-evals` still proves its bare arm.
  2. In every tracked text file that it rewrites, it removes each region from a line that holds `init:remove:begin` to the next line that holds `init:remove:end`, both lines included. A marker sits in a comment of the language of the file (`#`, `//`, `--`, `<!-- -->`, `/* */`, or `{/* */}` in JSX), and its line holds nothing but that comment, so the cut leaves no half line. A region holds one of the two blank lines around it, so the cut leaves no two blank lines in a row. A marker without its partner, a region that begins inside another one, and a marker line that holds anything else are findings that name the file and the line; init then changes nothing at all, because it reads every file and checks every marker before it writes any.
  3. Where a region is not enough, a starter file replaces a file: `tools/init/starter/<path>.starter` is written over `<path>`, and `tools/init/starter/` goes afterwards. The suffix keeps the checks of the template from reading a starter as a file of its kind. The starters are the home page, the layout, the API clients of the frontend, the configuration of knip, the README in both languages, the map of the edges between the contexts, and the list of the APIs that the web server calls.
- A script that reads the contexts from the tree, such as the one that applies their schemas or tags their images, and a module that takes the list of contexts, such as `infra/modules/database`, work with none: they loop over no context, and need no region.
- The replacement of the names runs after the three operations, over the starter files too. Without the samples, it also replaces `room-booking`, the short name of the sample system in `infra/live/system.hcl` that starts the names of the resources in AWS, with the project name. A translation whose English file changed gets the i18n-source marker of the new English text (TPL-0021).
- In a starter file, and in no other file, init then fills in two placeholders, so that the project can still find the samples. `init:template:url` becomes the URL of the template: `https://` and the module path of the template. A starter writes it as an autolink of Markdown, which the replacement of the names leaves alone, so that a second run changes nothing. `init:template:commit` becomes the full hash of the commit that init runs on: the working tree is clean, so that commit still holds the samples.
- In a repository that init leaves, no document states as a fact about the repository something that is true only with the samples. A document may still use the samples as an example or a model, when the reader can tell that they belong to the template and knows where to read them.
  - The README of the template becomes the README of a new project, from a starter: how to start, the next steps, and a section on the template. That section names the samples, the commit of the repository's own history that holds them, and the commands that show it (`git show <commit>:<path>`, `git worktree add ../samples <commit>`). Without that commit, as in a history that was squashed, the samples are read in the template. The table of what `make check` covers and the list of what the template decides stay out of the starter, which points to `make help` and `docs/adr/README.md` instead.
  - `ARCHITECTURE.md` has no starter, so that its general parts have one source. Each section first says what holds for every project made from the template, with `<context>` for the names, and then shows the samples as the example, in regions. The three paths of a request and of an event keep their steps in general words, and their diagrams are regions; so are the diagram of an account and the tables of the samples. One sentence near the top, true in both forms, names the samples, says that `make init` removes them, and says that the README of an initialized repository says where to read them.
  - A guide or a skill that tells the reader to copy, start from, or follow a sample keeps the sample as its model, and says near its top, in one sentence that is the same everywhere, that the models belong to the sample contexts of the template and that `README.md` says where to read them after `make init`. `AGENTS.md` says the same in the row of the guides. A part of a guide that describes the running sample system, such as the walk through a booking in `run-locally.md` or the seed data of the API fuzz run, is a region.
  - A comment or a style that only the samples make true is a region, or says what it says without them: the mail settings of Notification in `infra/live/<environment>/env.hcl` and the styles of the sample screens are regions.
- init never touches `docs/adr/template/` and `tools/init/`. The records keep their checksums (TPL-0001), and init keeps the names that it replaces and the markers that it looks for.
- `-dry-run` lists the removed paths, the files that lose regions with the number of lines, and the starter files that it would write, and writes nothing. A second run with the same arguments changes nothing.
- init removes the samples once. In a repository without the starter files, the samples are gone; in one with the record of the version (TPL-0027), init has run. A path there that a sample or the repository of the template had belongs to the project, such as a unit of its own context under `infra/live/`, or the page of a problem under a slug that a sample had, and init leaves it. For the same reason the list names the units of the samples one by one, and not their directories: a project that kept the samples puts the units of its own contexts next to them.
- `make test-init` (`tools/scripts/init-test.sh`), in `make check-all`, initializes two copies of HEAD outside the checkout, one without the samples and one with `-keep-samples`. In the first, the READMEs and `ARCHITECTURE.md`, in both languages, must name no sample outside the section of the README on the template and the sentence of `ARCHITECTURE.md` that says where the samples are (`init/samples-named`): the names of the three contexts and the words that only the samples have, in English and in Japanese. These four files alone, because they describe the repository as a whole and a team reads them first. Then it runs `make check`, and a second run of init must change nothing. In the second, it runs the checks that new names can break: the generated code, the build and the tests of the Go code, the rules of the architecture, and the types of the frontend. The other checks read there what `make check` of the template reads, and running them twice in `make check-all` cost a hosted runner twelve more minutes.
- `make test-init-all` (`tools/scripts/init-test.sh all`) initializes a copy of HEAD without the samples, as `make test-init` does, and runs `make check-all` in it: the local system starts there, the images build, the infrastructure is rehearsed on AWS Emulator, and the evaluation proves its bare arm.
  The copy runs a Docker Compose project of its own, named after the project, on ports of its own, so that a local system of the checkout keeps running, and the test removes the containers, the volumes, and the images of that project at the end. It removes them by the name of the project, so it names the project `init-test-all`, which nothing else on a machine has, and it starts nothing when a Compose project of that name exists already. The copy shares the providers of Terraform and the databases of Trivy with the checkout, instead of downloading them again.
  The target is no part of `make check-all`, which it runs itself. CI runs it in a job of its own, `init`, which the required job `check` waits for. A repository that init made holds no samples to remove, so init removes that job too.
- A team commits the result of init in a clone whose `origin/main` is still the commit of the template, so the checks that compare a change with its base see what init removed. The copies of `make test-init` have that branch too. The check that would stop the commit is `lint-events-breaking`, which fails on a deleted schema of an event: it lets the schemas of a context go when the context publishes nothing any more and no context receives its events (TPL-0013), which holds for the samples after init.

### Consequences

- Good, because a team gets a repository without the samples whose checks pass, in one command.
- Good, because the samples stay in the template, where every check runs on them and they show how a context is built.
- Good, because a change that adds a sample file outside the list, or a link to a sample document, fails `make test-init` in the template, not the first `make check` of a team.
- Good, because the local system of an initialized repository starts, and its slow checks pass, before the team adds a context.
- Good, because an initialized repository describes itself, and a team can still read the samples in its own history, with the commit that its README names.
- Bad, because the starter files are checked by `make test-init` alone, which runs in `make check-all` and takes about a minute: a broken starter passes `make check` of the template. The two starters of generated files are the exception, the map of the edges and the list of the APIs of the web server: a test of each generator, in `make check`, compares the starter with what the generator writes for a repository without the samples.
- Bad, because knip watches fewer files until the first feature. The building blocks that no feature imports yet, such as `outcome.ts` and the shared components, are entries of the starter of `knip.jsonc`, and knip does not report an export of an entry that nothing uses. A comment says to remove the line of a file when a feature imports it.
- Bad, because the markers are lines of the files of the template that a reader has to skip.
- Bad, because init writes the i18n-source marker itself instead of importing `tools/internal/i18n`: init keeps its own files as they are, import paths included, and the module path of `tools/` changes under it. When the two disagree, `lint-i18n` fails in `make test-init`.
- Bad, because the slow checks of an initialized repository are proven in the CI job `init` alone, which takes as long as `make check-all` and more: a change that breaks only them passes `make check-all` of the template.
- Bad, because two READMEs must be kept true, that of the template and the starter, and only `make test-init` checks the starter.
- Bad, because a team reads the samples from the history or from the template, under the names and the module path of the template, and not in its working tree. A guide that names a sample file as its model points to a path that the working tree does not have.
- Bad, because a reader of the template's `ARCHITECTURE.md` meets the markers of the regions in every section.
- Bad, because the guard of `make test-init` reads four files: a guide that states a fact of the samples as a fact of the repository passes it, and only review catches it.

### Confirmation

- `make test-init`, in `make check-all`, proves that the READMEs and `ARCHITECTURE.md` of the copy without the samples name them only where they may, that `make check` passes in that copy, that the checks of the names pass in the copy with them, and that a second run changes nothing, also after the copy got a unit and the page of a problem at paths that the samples had. Its case in the self-test (`tools/selftest/selftest.sh`) proves that a region without its end fails the target with a finding that names the file and the line.
- `make test-init-all`, in the CI job `init`, proves that `make check-all` passes in the copy without the samples, the local system and the images included.
- The unit tests of `tools/init` prove each operation and each of its errors, the two placeholders of the starter files among them.

## Pros and Cons of the Options

### init removes the samples by default, through a list of paths, marked regions, and starter files, and `make test-init` proves the result

- Good, because one command leaves a repository whose checks pass.
- Good, because a sample part of a shared file is marked where it is, so a change next to it sees the marker.
- Bad, because the regions and the starter files are proven only through `make test-init`, in `make check-all`.

### A template without samples, and the samples in another repository

- Good, because the template holds nothing to remove.
- Bad, because the checks of the template would run on no context: the rules of the architecture, the generated code, the API tests, and the checks of the events would have nothing to check, and a broken rule would show only in the other repository.
- Bad, because two repositories that must change together drift apart.

### A list of the sample paths in a guide, for removal by hand

- Good, because it needs no code.
- Bad, because the parts of shared files need judgment, and the failing checks show up one at a time.
- Bad, because nothing notices when the guide falls behind the samples.

### Patches that init applies to the shared files

- Good, because the files of the template carry no markers.
- Bad, because a patch stops applying after a change near the lines that it changes, and it lives far from the file that it changes.

## More Information

- `README.md`, "Use the template", says what a team runs.
- TPL-0021 describes the translations and their markers, and TPL-0023 describes `make check-all` and the time budget of `make check`.
- On 2026-12-19 the list of the starters gained the two of TPL-0033, the map of the edges and the list of the APIs of the web server, with the tests that hold them.
