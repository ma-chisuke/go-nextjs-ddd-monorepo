# Initialize a repository created from the template: remove the sample
# bounded contexts, replace the Go module path and the project name, and reset
# the changelog. The command is tools/init (TPL-0026). Take a later version of
# the template into such a repository: tools/scripts/template-update.sh
# (TPL-0029, docs/guides/template-update.md).

CHECK_ALL_TARGETS += test-init test-template-update

.PHONY: init template-update

init: ## Make a copy of the template your own: MODULE=github.com/<owner>/<repo> [NAME=<name>] [KEEP_SAMPLES=1] [DRY_RUN=1]
	@cd tools && go build -o "$(CURDIR)/.cache/bin/init" ./init
	@.cache/bin/init -C "$(CURDIR)" -module "$(MODULE)" -name "$(NAME)" \
		$(if $(filter 1,$(KEEP_SAMPLES)),-keep-samples) $(if $(filter 1,$(DRY_RUN)),-dry-run)

# The update reads the version and the arguments of init from
# .template-origin.toml. MODULE, NAME, and KEEP_SAMPLES give the arguments
# once, where the init that wrote the record recorded none; TEMPLATE names
# another place to fetch the template from than the url of the record, and
# FROM the version to start from where the record finds none.
template-update: ## Take a later version of the template: VERSION=<tag> [DRY_RUN=1]; once, MODULE=<module> [NAME=<name>] [KEEP_SAMPLES=1]
	@tools/scripts/template-update.sh $(if $(filter 1,$(DRY_RUN)),--dry-run) \
		$(if $(TEMPLATE),--template "$(TEMPLATE)") $(if $(FROM),--from "$(FROM)") \
		$(if $(MODULE),--module "$(MODULE)") $(if $(NAME),--name "$(NAME)") \
		$(if $(KEEP_SAMPLES),--keep-samples $(if $(filter 1,$(KEEP_SAMPLES)),true,false)) \
		"$(VERSION)"

# What init leaves is a repository whose checks pass: init runs on two copies
# of HEAD, one without the samples and one with them. `make check` runs in
# the first, and the checks that new names can break in the second
# (tools/scripts/init-test.sh). The starter files of
# tools/init/starter/ are checked nowhere else, but for the two of generated
# files, which the tests of their generators hold. init reads every tracked
# file, so any file in scope starts the test.
test-init:
	@$(TASK) $@ 'if [ -n "$$($(FILES))" ]; then tools/scripts/init-test.sh; fi'

# The slow checks of what init leaves: `make check-all` in a copy of HEAD
# without the samples, where the local system starts on ports of its own and
# in a Compose project of its own, which the test removes at the end
# (tools/scripts/init-test.sh all). It runs `make check-all` itself and takes
# many minutes, so it is no part of `make check-all`: CI runs it in a job of
# its own (.github/workflows/ci.yml).
.PHONY: test-init-all
test-init-all: ## Prove that make check-all passes in what make init leaves (slow; needs Docker)
	@$(TASK) $@ 'tools/scripts/init-test.sh all'

# The update to HEAD (tools/scripts/template-update-test.sh): the cases of the
# merge, on a small template of two versions; then a copy of the newest tag,
# initialized as a project, takes HEAD without a conflict, and `make check`
# passes in it, and a file that the project rewrote comes out as a conflict.
# Any file can change what the update takes, so any file in scope starts the
# test. It needs the tags of the releases, which the checkout of CI fetches.
test-template-update:
	@$(TASK) $@ 'if [ -n "$$($(FILES))" ]; then tools/scripts/template-update-test.sh; fi'
