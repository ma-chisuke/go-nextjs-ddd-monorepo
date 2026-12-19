# GitHub: the inputs that the workflows in .github/workflows need, and the
# settings of the repository itself (docs/guides/github-settings.md).

.PHONY: codeql-languages lint-pr-title github-settings

CHECK_TARGETS += test-commit-msg

# The script behind the commit-msg hook and lint-pr-title, tried on good and
# bad subjects in several locales; and the script that gives lint-pr-title
# its title, tried with a stand-in for gh.
test-commit-msg:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "tools/scripts/commit-msg.sh" "tools/tests/commit_msg_test.sh")" ]; then tools/tests/commit_msg_test.sh; fi; \
		if [ -n "$$($(FILES) "tools/scripts/pr-title.sh" "tools/tests/pr_title_test.sh")" ]; then tools/tests/pr_title_test.sh; fi'

# The CodeQL languages that have source files, as the JSON matrix of codeql.yml.
codeql-languages:
	@tools/github/codeql-languages.sh

# A pull request is squash-merged with its title as the commit message, and
# release-please reads that message on main. CI passes the number of the
# pull request in PR_NUMBER, and the target asks GitHub for the title as it
# is now: after a title is corrected, running the failed job again is enough.
#   PR_NUMBER=12 make lint-pr-title
#   PR_TITLE='feat: add orders' make lint-pr-title
lint-pr-title:
	@title="$$(tools/scripts/pr-title.sh)" || exit 2; printf '%s\n' "$$title" | tools/scripts/commit-msg.sh -

# Compare the settings of the repository on GitHub with the guide and print the
# differences. APPLY=1 changes them. REPO=<owner>/<name> picks another repository.
github-settings:
	@tools/github/apply-settings.sh $(if $(APPLY),--apply) $(REPO)
