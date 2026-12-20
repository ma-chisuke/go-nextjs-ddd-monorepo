# Checks that apply to every file, and the formats without a home of their own:
# YAML, JSON, TOML, shell, and Dockerfiles.

FMT_TARGETS += fmt-prettier fmt-toml fmt-shell
CHECK_TARGETS += fmt-check-prettier fmt-check-toml fmt-check-shell \
	lint-yaml lint-toml lint-schema lint-shell lint-dockerfile \
	lint-typos lint-editorconfig lint-secrets lint-ignore-comments test-check \
	test-schema-remote lint-check-groups
CHECK_ALL_TARGETS += lint-schema-remote

PRETTIER_GLOBS := "*.yaml" "*.yml" "*.json" "*.jsonc" "*.json5" "*.js" "*.jsx" "*.mjs" "*.cjs" "*.ts" "*.tsx" "*.css"
SHELL_GLOBS := "*.sh"
# <Dockerfile>.dockerignore names the build context of that Dockerfile; it is
# not a Dockerfile.
DOCKERFILE_GLOBS := "*Dockerfile" "*Dockerfile.*" "*.Dockerfile" ":(exclude)*.dockerignore"

fmt-prettier:
	@$(FILES) $(PRETTIER_GLOBS) | xargs -r prettier --write --log-level warn

fmt-check-prettier:
	@$(TASK) $@ '$(FILES) $(PRETTIER_GLOBS) | xargs -r prettier --check --log-level warn'

fmt-toml:
	@$(FILES) "*.toml" | RUST_LOG=warn xargs -r taplo format

# taplo names the file only in a log line, which not every build prints, so
# the finding is written here.
fmt-check-toml:
	@$(TASK) $@ 'code=0; for f in $$($(FILES) "*.toml"); do taplo format --check "$$f" > /dev/null 2>&1 || { echo "$$f:1: [taplo/format] the file is not formatted. Fix: run make fmt"; code=1; }; done; exit $$code'

fmt-shell:
	@$(FILES) $(SHELL_GLOBS) | xargs -r shfmt --write

fmt-check-shell:
	@$(TASK) $@ '$(FILES) $(SHELL_GLOBS) | xargs -r shfmt --diff'

lint-yaml:
	@$(TASK) $@ '$(FILES) "*.yaml" "*.yml" | xargs -r yamllint --strict --format parsable'

lint-toml:
	@$(TASK) $@ '$(FILES) "*.toml" | RUST_LOG=warn xargs -r taplo lint --no-schema'

# Configuration files validated against the schemas bundled with
# check-jsonschema, so this check needs no network.
lint-schema:
	@$(TASK) $@ '\
		$(FILES) "renovate.json" "renovate.json5" ".github/renovate.json" ".github/renovate.json5" | xargs -r check-jsonschema --builtin-schema vendor.renovate; \
		$(FILES) "compose.yaml" "compose.*.yaml" | xargs -r check-jsonschema --builtin-schema vendor.compose-spec; \
		$(FILES) ".github/ISSUE_TEMPLATE/*.yml" | xargs -r check-jsonschema --builtin-schema vendor.github-issue-forms'

# Configuration files whose schema is fetched from its publisher. The script
# runs check-jsonschema again when a schema did not come, and names that
# failure as one of the network.
SCHEMA_REMOTE := tools/scripts/schema-remote.sh
lint-schema-remote:
	@$(TASK) $@ '\
		$(FILES) "lefthook.yml" | $(SCHEMA_REMOTE) https://raw.githubusercontent.com/evilmartians/lefthook/v2.2.4/schema.json; \
		$(FILES) "mise.toml" | $(SCHEMA_REMOTE) https://mise.jdx.dev/schema/mise.json; \
		$(FILES) ".devcontainer/devcontainer.json" | $(SCHEMA_REMOTE) https://raw.githubusercontent.com/devcontainers/spec/c95ffeed1d059abfe9ffbe79762dc2fa4e7c2421/schemas/devContainer.schema.json; \
		$(FILES) ".claude/settings.json" | $(SCHEMA_REMOTE) https://json.schemastore.org/claude-code-settings.json'

# The script of lint-schema-remote, tried with a stand-in for check-jsonschema
# on a schema that comes late, one that never comes, and a file that breaks
# its schema.
test-schema-remote:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/schema-remote.sh" "tools/tests/schema_remote_test.sh")" ]; then tools/tests/schema_remote_test.sh; fi'

lint-shell:
	@$(TASK) $@ '$(FILES) $(SHELL_GLOBS) | xargs -r shellcheck --format=gcc --external-sources'

# The script that runs the checks, tried on runs that pass, fail, and pass
# over the time budget.
test-check:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/check.sh" "tools/scripts/task.sh" "tools/tests/check_test.sh")" ]; then tools/tests/check_test.sh; fi'

# The groups of checks that CI runs on runners of their own (Makefile): each
# names slow checks that exist, none twice, and the workflow starts a job for
# exactly the groups, so that no check is left out of CI.
lint-check-groups:
	@$(TASK) $@ 'tools/scripts/check-groups.sh .github/workflows/ci.yml "$(CHECK_ALL_TARGETS)" $(foreach group,$(CHECK_GROUPS),"$(group)=$(strip $(CHECK_GROUP_$(group)))")'

# A comment that turns a check off for one place, such as `//nolint`: only
# those that ignore-comments.allow names, each with its reason (TPL-0020). It
# reads every file of the repository, whatever the scope of the run.
lint-ignore-comments:
	@$(TASK) $@ 'tools/scripts/ignore-comments.sh'

lint-dockerfile:
	@$(TASK) $@ '$(FILES) $(DOCKERFILE_GLOBS) | xargs -r hadolint --no-color'

lint-typos:
	@$(TASK) $@ '$(FILES) | xargs -r typos --format brief --force-exclude'

lint-editorconfig:
	@$(TASK) $@ '$(FILES) | xargs -r editorconfig-checker -no-color -format gcc'

# Secrets: the staged changes before a commit, otherwise the working tree.
# The secret itself is never printed.
GITLEAKS_REPORT := --no-banner --redact --log-level error --report-format template --report-template tools/gitleaks/findings.tpl --report-path -
lint-secrets:
ifeq ($(CHECK_SCOPE),staged)
	@$(TASK) $@ 'gitleaks git --staged $(GITLEAKS_REPORT)'
else
	@$(TASK) $@ 'gitleaks dir $(GITLEAKS_REPORT) .'
endif
