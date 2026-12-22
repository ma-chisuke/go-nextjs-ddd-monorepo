# The whole local system in Docker Compose (TPL-0017), and the smoke test that
# runs one scenario across the services over real HTTP. The steps are in
# tools/scripts/stack.sh.

CHECK_ALL_TARGETS += smoke e2e

STACK := tools/scripts/stack.sh

# What goes into the images or into the system: a change to any of these
# starts the smoke test and the scan of the images (make/security.mk).
STACK_SOURCES := "backend" "frontend" "pnpm-lock.yaml" "contracts" "db" "compose.yaml" "infra/local" "infra/modules" "infra/live/_units/contexts/*.jobs.json" "tools/scripts/aws.sh"

.PHONY: up down api-token

up: ## Start the local system: PostgreSQL with every schema, and every service
	@$(STACK) up

down: ## Stop the local system; the data of PostgreSQL stays (db-down deletes it)
	@$(STACK) down

# A token for a request with curl to an API of the local system, which web
# signs for a person, as the frontend does (TPL-0030): the person someone,
# unless PERSON names another, with the email address <person>@example.com,
# unless EMAIL gives another. It lasts a minute, unless LIFETIME says
# otherwise, such as 10m:
#   curl -H "Authorization: Bearer $(make -s api-token API=facility)" http://127.0.0.1:18081/rooms
api-token: ## Print a token for an API of the local system: make api-token API=<context> [PERSON=<id>] [EMAIL=<address>] [ROLES=<a,b>]
	@LIFETIME="$(LIFETIME)" $(STACK) token "$(API)" "$(PERSON)" "$(ROLES)" "$(EMAIL)"

# The smoke test of backend/test/smoke: a scenario across the APIs over real
# HTTP, with every response checked against the API documents, and the mail
# that the events of the scenario cause. Without a smoke test, it shows that
# every service starts and is healthy. It starts the services on the
# PostgreSQL and the AWS Emulator that db-server and aws-server started
# (make/db.mk, make/aws.mk), stops the services that it started, and leaves
# those two running.
smoke e2e: | db-server
smoke: ## Start the local system and run the smoke test against it
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(STACK_SOURCES))" ]; then $(STACK) smoke; fi'

# The scenarios of a person in a browser, from a screen to the mail, with
# Playwright (frontend/e2e). It starts the system as the smoke test does, and
# waits for the smoke test when both run (tools/scripts/stack.sh).
e2e: ## Start the local system and run the end-to-end test in a browser
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(STACK_SOURCES))" ]; then $(STACK) e2e; fi'
