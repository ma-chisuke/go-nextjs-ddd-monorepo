# The self-test of the checks: each target in CHECK_TARGETS must fail on a
# known-bad input and pass on a known-good one. See tools/selftest/selftest.sh.
# Its cases use the sample contexts as fixtures, so `make init` removes it
# with them (TPL-0026).

CHECK_ALL_TARGETS += selftest

# The longest check, and the one that competes most with the others: a runner
# of its own in CI (Makefile).
CHECK_GROUPS += selftest
CHECK_GROUP_selftest := selftest

# Its copies run the checks that need PostgreSQL on the server of this
# checkout (make/db.mk).
selftest: | db-server

# In `make check-all`, one status line like every other check; on its own,
# one line per case.
selftest: ## Prove that every check catches a bad input and passes a good one
ifdef CHECK_STATE_DIR
	@$(TASK) $@ 'MAKE="$(MAKE)" JOBS=$(JOBS) tools/selftest/selftest.sh $(CHECK_TARGETS)'
else
	@MAKE="$(MAKE)" JOBS=$(JOBS) tools/selftest/selftest.sh $(CHECK_TARGETS)
endif
