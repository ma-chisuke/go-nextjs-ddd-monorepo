# API contracts: Redocly CLI lints the OpenAPI 3.1 documents in contracts/http
# and the AsyncAPI 3.0 documents in contracts/events. Settings: redocly.yaml.
# oasdiff finds the breaking changes of each OpenAPI document. The Go tool in
# tools/cmd/callers checks who may call each API, and the one in
# tools/cmd/edges writes the map of the edges between the contexts
# (TPL-0033).

CHECK_TARGETS += lint-contracts lint-contracts-breaking lint-callers

CONTRACT_GLOBS := "contracts/*.openapi.yaml" "contracts/*.asyncapi.yaml"

# No telemetry and no update check, so the check never leaves the machine.
export REDOCLY_TELEMETRY := off
export REDOCLY_SUPPRESS_NOTIFICATIONS := true

# Redocly writes its progress to stderr. The report goes through jq, and the
# rest of stderr (a broken document or configuration) is shown on failure.
REDOCLY_STDERR := .cache/redocly.stderr
REDOCLY_PROGRESS := ^(validating .*|.*: validated in .*|❌ Validation failed.*|run .redocly lint --generate-ignore-file.*|Woohoo!.*|[[:space:]]*)\$$

# Who may call an API is the list x-callers at the root of its document: web,
# and the contexts that call it (TPL-0033). Redocly cannot know the contexts
# of the repository, so the rules of that list (callers/*) are those of
# tools/cmd/callers. They run on every API document after Redocly, when a
# document or the tool is in scope, and the check fails when either fails.
CALLERS := cd tools && go run ./cmd/callers -root "$(CURDIR)"
CALLERS_TOOL := "tools/cmd/callers/*" "tools/internal/callers/*"

lint-contracts:
	@$(TASK) $@ 'mkdir -p .cache; status=0; \
		($(FILES) $(CONTRACT_GLOBS) \
			| xargs -r redocly lint --config=redocly.yaml --lint-config=error --format=json --max-problems=1000 2> $(REDOCLY_STDERR) \
			| jq -r -f tools/redocly/findings.jq || { grep -Ev "$(REDOCLY_PROGRESS)" $(REDOCLY_STDERR); exit 1; }) || status=1; \
		if [ -n "$$($(FILES) "contracts/http/*" $(CALLERS_TOOL))" ]; then ($(CALLERS) lint) || status=1; fi; \
		exit $$status'

# The callers that each API document names agree with the clients of the API:
# each context that generates a client of it from the document, and the
# frontend when a module of frontend/src imports the types generated from the
# document, is named, and each name has such a client (TPL-0033). Each client
# lists the operations that it calls, by the operationIds of the document:
# a context in the configuration of oapi-codegen of its client, the frontend
# in frontend/src/lib/api/<context>.operations.yaml. The check reads every
# document and every client, whatever the scope.
CALLERS_SOURCES := "contracts/http/*" "*oapi-codegen.yaml" "frontend/src/*" $(CALLERS_TOOL)

lint-callers:
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(CALLERS_SOURCES))" ]; then $(CALLERS) clients; fi'

# Each OpenAPI document against the same file at the base commit, the merge
# base with origin/main or with CHECK_BASE (TPL-0007, layer 6). Offline: the
# base comes from Git. See tools/scripts/contracts-breaking.sh.
lint-contracts-breaking:
	@$(TASK) $@ '$(FILES) "contracts/http/*.openapi.yaml" | tools/scripts/contracts-breaking.sh'

# Requests that Schemathesis generates from each OpenAPI document, sent to the
# API of its context, built from this checkout and run on a database of its
# own on the local PostgreSQL (TPL-0007, layer 5). It needs PostgreSQL and
# takes minutes, so it runs in check-all, when a file in scope can change what
# the APIs answer: a document, Go code, SQL, or the check itself. See
# tools/scripts/api-fuzz.sh and tools/schemathesis/.
CHECK_ALL_TARGETS += test-api-fuzz

test-api-fuzz: | db-server
test-api-fuzz:
	@$(TASK) $@ 'if [ -n "$$($(FILES) "contracts/http/*" $(GO_GLOBS) "*.sql" "tools/schemathesis/*" "tools/scripts/api-fuzz.sh")" ]; then tools/scripts/api-fuzz.sh; fi'

# The JSON Schema of each event, contracts/events/<context>/<Name>.v<N>.json
# (TPL-0013), and the AsyncAPI documents next to them, with the Go tool in
# tools/cmd/events. The rules are in docs/guides/event-changes.md.

GEN_TARGETS += gen-events
CHECK_TARGETS += gen-check-events lint-events lint-events-breaking

EVENTS := cd tools && go run ./cmd/events -root "$(CURDIR)"
# The files that the checks read, and the checks themselves.
EVENT_SOURCES := "contracts/events/*" "tools/cmd/events/*" "tools/internal/events/*"

# What each context that consumes events subscribes to, from its AsyncAPI
# document (TPL-0031): infra/subscriptions/<context>.gen.json for the
# infrastructure, and the types that the handler in its adapter/event/ reads.
gen-events:
	@$(EVENTS) gen

gen-check-events:
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(EVENT_SOURCES))" ]; then $(EVENTS) gen-check; fi'

# Each schema is well formed, a message of the AsyncAPI document of its
# context refers to it, and each operation that receives leads to an event. A
# schema depends on those documents, so any file in scope starts a run over
# every schema, whatever the scope.
lint-events:
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(EVENT_SOURCES))" ]; then \
		env -u CHECK_SCOPE -u CHECK_FILES $(FILES) "contracts/events/*.json" | ($(EVENTS) lint); fi'

# Each schema in scope against the same file at the base commit, as
# lint-contracts-breaking does, and every schema of the base must still exist.
# A deleted file is never in scope, so a change that only deletes a schema is
# caught by a run over every file, such as `make check` without a scope.
# See tools/scripts/events-breaking.sh.
lint-events-breaking:
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(EVENT_SOURCES))" ]; then \
		$(FILES) "contracts/events/*.json" | tools/scripts/events-breaking.sh; fi'

# The map of the edges between the contexts, docs/generated/edges.md
# (TPL-0033): who calls which operations of which API, from the list of the
# operations of each client, and who receives which versions of which events
# from whom, from the AsyncAPI documents. The Go tool in tools/cmd/edges
# reads both through the packages of the callers and the events commands.
# Like every generated file, the map itself is in no scope (.lintignore), so
# the check runs when one of its sources is in scope, and every run over all
# files runs it.
GEN_TARGETS += gen-edges
CHECK_TARGETS += gen-check-edges

EDGES := cd tools && go run ./cmd/edges -root "$(CURDIR)"
EDGES_SOURCES := "*oapi-codegen.yaml" "frontend/src/lib/api/*.operations.yaml" "contracts/events/*.asyncapi.yaml" \
	"tools/cmd/edges/*" "tools/internal/edges/*" "tools/internal/callers/*" "tools/internal/events/*"

gen-edges:
	@$(EDGES) gen

gen-check-edges:
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(EDGES_SOURCES))" ]; then $(EDGES) gen-check; fi'
