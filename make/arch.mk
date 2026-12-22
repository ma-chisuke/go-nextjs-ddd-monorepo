# The architecture of the Go backend: the boundaries between bounded contexts
# (TPL-0005), the layers inside a context (TPL-0004), routes that come only
# from generated code (TPL-0007), SQL that stays in its own schema (TPL-0009),
# the glossary of each context (TPL-0003), synchronous calls between
# contexts that go one step deep (TPL-0033), and the jobs of each context,
# which its command and its unit in infra/live/_units/contexts/ both list
# (TPL-0036). The rules are in the Go tool in
# tools/cmd/arch; they derive from the directory layout, so a new context
# needs no change here.

CHECK_TARGETS += lint-arch

# The files that the rules read, and the rules themselves: the rule one-step
# also reads the callers in the API documents and the configurations of the
# generated clients, through tools/internal/callers, and the rule job-list the
# units of the contexts and the jobs beside them. Generated Go files are on
# .lintignore, so a change to them alone does not start the check; the
# hand-written files next to them do.
ARCH_SOURCES := "backend/*.go" "backend/*.sql" "backend/go.mod" "docs/contexts/*" \
	"contracts/http/*" "backend/*oapi-codegen.yaml" "infra/live/_units/contexts/*" \
	"tools/cmd/arch/*" "tools/internal/arch/*" "tools/internal/callers/*"

# The check reads the whole backend: a rule about one file depends on others,
# such as the glossary on the code. So any file in scope starts a full run.
lint-arch:
	@$(TASK) $@ 'if [ -n "$$($(FILES) $(ARCH_SOURCES))" ]; then cd tools && go run ./cmd/arch -root "$(CURDIR)"; fi'
