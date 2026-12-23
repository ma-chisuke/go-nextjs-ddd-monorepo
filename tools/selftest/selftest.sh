#!/usr/bin/env bash
# The self-test of the checks. Every check target must fail on a known-bad
# input and name the expected rule, and pass on a known-good input. The cases
# run the real make targets, so they test the wiring (which files a target
# selects, its scope, its output), not only the tools.
#
# Usage: make selftest                          every case
#        make selftest SELFTEST_ONLY=<text>     the cases whose name holds <text>
#        make selftest VERBOSE=1                also what each check printed
#
# How it works: the tracked files and the untracked files that Git does not
# ignore are copied to a temporary directory outside the working tree, with
# node_modules and .venv linked, and committed to a new Git repository. Each
# case gets its own copy of it, writes its fixtures there, and runs
# `make <target>` in it. Cases run in parallel, $JOBS at a time.
#
# Add a case: write a function named case_<target>, with the dashes of the
# target written as underscores. Another case for the same target adds
# __<variant> to the name. The name decides the target under test:
#
#   case_lint_sql() {
#     put db/schema.sql 'CREATE TABLE t (name varchar(10));'
#     fails 'prefer-text-field'      # `make lint-sql` fails and names the rule
#     put db/schema.sql 'CREATE TABLE t (name text);'
#     passes                         # `make lint-sql` passes
#   }
#
# The helpers:
#   put <path> [<text>]           write a file in the copy: the text, or stdin
#   drop <path>                   remove a file or a directory from the copy
#   run <command>...              run a command in the copy (`run git add a.sh`)
#   commit <message>              commit what is staged in the copy
#   fails <text> [VAR=value]...   run the target: it must fail and print <text>
#   passes [VAR=value]...         run the target: it must pass
#   prints <text>, omits <text>   the output of the last run holds, or lacks, <text>
#
# Every target that make passes as an argument (CHECK_TARGETS) needs a case, or
# the self-test fails. A fixture that would trip the checks of this repository
# itself, such as a misspelling or a secret, is put together at run time, so
# that this file stays clean.
set -uo pipefail

case "$0" in
  /*) self=$0 ;;
  *) self="$PWD/$0" ;;
esac
repo=$(git rev-parse --show-toplevel) || exit 2
cd "$repo" || exit 2

jobs="${JOBS:-8}"
only="${SELFTEST_ONLY:-}"
verbose="${VERBOSE:-0}"
make_cmd="${MAKE:-make}"

# Nothing from the calling make or the scope of a check may leak into the copies.
unset MAKEFLAGS MFLAGS MAKELEVEL MAKEOVERRIDES CHECK_SCOPE CHECK_FILES CHECK_BASE CHECK_STATE_DIR VERBOSE
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX

# ---------------------------------------------------------------------------
# Helpers for the cases. A case runs in a subshell, in its copy ($COPY), with
# the target under test in $TARGET.

die() {
  printf 'selftest: %s\n' "$*"
  exit 1
}

put() {
  mkdir -p "$(dirname "$COPY/$1")" || die "cannot create the directory of $1"
  if [ "$#" -ge 2 ]; then
    printf '%s\n' "$2" > "$COPY/$1"
  else
    cat > "$COPY/$1"
  fi
}

drop() {
  rm -rf "${COPY:?}/$1"
}

run() {
  (cd "$COPY" && "$@") > "$OUT" 2>&1 || {
    cat "$OUT"
    die "command failed: $*"
  }
}

commit() {
  run git commit --quiet --no-verify --message "$1"
}

# Run the target under test with the given variables.
make_target() {
  (cd "$COPY" && env "$@" "$make_cmd" --no-print-directory "$TARGET") > "$OUT" 2>&1
  STATUS=$?
  LAST="make $TARGET${*:+ with $*}"
}

report() {
  printf '%s\n--- output of %s:\n' "$1" "$LAST"
  cat "$OUT"
  exit 1
}

fails() {
  local text=$1
  shift
  make_target "$@"
  if [ "$STATUS" -eq 0 ]; then
    report "expected $LAST to fail, but it passed"
  fi
  prints "$text"
  if [ "$verbose" = 1 ]; then
    printf -- '--- %s:\n' "$LAST"
    cat "$OUT"
  fi
}

passes() {
  make_target "$@"
  if [ "$STATUS" -ne 0 ]; then
    report "expected $LAST to pass, but it failed"
  fi
}

prints() {
  grep -qF -- "$1" "$OUT" || report "expected the output of $LAST to name '$1'"
}

omits() {
  if grep -qF -- "$1" "$OUT"; then
    report "expected the output of $LAST not to name '$1'"
  fi
}

# ---------------------------------------------------------------------------
# Cases: the files that every check looks at, and the scope of tools/scripts/files.sh.

case_fmt_check_prettier() {
  put selftest.json '{"a":1}'
  fails '[warn] selftest.json'
  put selftest.json '{ "a": 1 }'
  passes
}

case_fmt_check_prettier__release() {
  # release-please writes its manifest on one line, as Prettier would not.
  # The file is generated, so the release pull request must pass.
  put .github/release-please-manifest.json '{".":"0.1.0"}'
  passes
}

case_fmt_check_toml() {
  put selftest.toml 'a=1'
  fails 'selftest.toml'
  put selftest.toml 'a = 1'
  passes
}

case_lint_toml() {
  put selftest.toml 'a = '
  fails 'selftest.toml'
  put selftest.toml 'a = 1'
  passes
}

case_fmt_check_shell() {
  put selftest.sh << 'EOF'
#!/usr/bin/env bash
if true; then
echo ok
fi
EOF
  fails 'selftest.sh'
  put selftest.sh << 'EOF'
#!/usr/bin/env bash
if true; then
  echo ok
fi
EOF
  passes
}

case_lint_shell() {
  put selftest.sh << 'EOF'
#!/usr/bin/env bash
echo $1
EOF
  fails 'SC2086'
  put selftest.sh << 'EOF'
#!/usr/bin/env bash
echo "$1"
EOF
  passes
}

case_lint_yaml() {
  put selftest.yaml << 'EOF'
a: 1
a: 2
EOF
  fails 'key-duplicates'
  put selftest.yaml 'a: 1'
  passes
}

case_lint_schema() {
  put compose.yaml << 'EOF'
services:
  web:
    image: nginx:1.29
    restart_policy: always
EOF
  fails 'compose.yaml'
  put compose.yaml << 'EOF'
services:
  web:
    image: nginx:1.29
    restart: always
EOF
  passes
}

case_lint_dockerfile() {
  put Dockerfile << 'EOF'
FROM ubuntu:latest
USER 65534
EOF
  fails 'DL3007'
  put Dockerfile << 'EOF'
FROM alpine:3.22
USER 65534
EOF
  passes
}

# The Dockerfile of the backend is in scope, and passes as it is.
case_lint_dockerfile__backend() {
  local dockerfile
  dockerfile=$(sed 's/^FROM gcr.io[^ ]*/FROM ubuntu:latest/' "$COPY/backend/Dockerfile")
  put backend/Dockerfile "$dockerfile"
  fails 'backend/Dockerfile'
  prints 'DL3007'
  run git checkout -- backend/Dockerfile
  passes
}

case_lint_typos() {
  local word
  word=$(printf 't%s' 'eh')
  put notes.txt "A sentence with $word word."
  fails "\`$word\`"
  put notes.txt 'A sentence with the word.'
  passes
}

case_lint_editorconfig() {
  put notes.txt "$(printf 'Trailing space %s' '')"
  fails 'notes.txt'
  put notes.txt 'No trailing space'
  passes
}

# An AWS access key ID that looks real, put together at run time.
fake_secret() {
  printf 'aws_access_key_id = %s%s\n' 'AKIA' 'Q2X7K3ZL4MWP5RT6'
}

case_lint_secrets() {
  put config/credentials "$(fake_secret)"
  fails 'aws-access-token'
  omits 'Q2X7K3ZL4MWP5RT6'
  put config/credentials 'The access key comes from the environment.'
  passes
}

case_lint_secrets__staged() {
  put config/staged "$(fake_secret)"
  run git add config/staged
  fails 'aws-access-token' CHECK_SCOPE=staged
  # The staged mode looks at the staged changes only.
  run git reset --quiet config/staged
  passes CHECK_SCOPE=staged
}

# Two lines of an API document as oapi-codegen embeds it in api.gen.go, of
# which gitleaks reads the end of the first as the name of a key and the
# second as its value. Put together at run time, as fake_secret is.
embedded_document() {
  printf 'package http\n\nvar swaggerSpec = []string{\n'
  printf '\t"H4sIAAAAAAAC/9xYW2/bNhR%s9aB",\n\t"%s",\n}\n' 'Key' \
    '7Fxbcxs3sv4rOLN5SCojiqIkZ8U8Kd4kqz1O1iXL5QdT5ww40yQRDwEawIjmpnh++6luXObCEUl548Sp'
}

# The embedded document is no secret in the generated server of a context,
# and the same lines are a finding in any other file.
case_lint_secrets__embedded_document() {
  put backend/internal/sample/internal/adapter/http/api.gen.go "$(embedded_document)"
  passes
  # The staged mode reads the same lines.
  run git add backend/internal/sample/internal/adapter/http/api.gen.go
  passes CHECK_SCOPE=staged
  put backend/internal/sample/internal/adapter/http/document.go "$(embedded_document)"
  fails 'adapter/http/document.go:4: [generic-api-key]'
  drop backend/internal/sample/internal/adapter/http/document.go
  passes
}

# A key that someone writes into the generated server is still found.
case_lint_secrets__key_in_the_generated_server() {
  put backend/internal/sample/internal/adapter/http/api.gen.go "$(
    embedded_document
    printf '\nvar apiKey = "%s%s"\n' 'Zx9Kq2Lm8Tn4Vb6Hc1Jd' '5Rw7Yp3Gs0Fa'
  )"
  fails 'adapter/http/api.gen.go:8: [generic-api-key]'
  omits '5Rw7Yp3Gs0Fa'
  put backend/internal/sample/internal/adapter/http/api.gen.go "$(embedded_document)"
  passes
}

case_lint_md() {
  put notes.md << 'EOF'
# Notes

### Skipped a level
EOF
  fails 'MD001'
  put notes.md << 'EOF'
# Notes

## One level down
EOF
  passes
}

case_lint_prose_en() {
  put notes.md << 'EOF'
# Notes

Format the files, e.g. with Prettier.
EOF
  fails 'Google.Latin'
  put notes.md << 'EOF'
# Notes

Format the files, for example with Prettier.
EOF
  passes
}

case_lint_prose_ja() {
  put notes.ja.md << 'EOF'
# メモ

この文書は日本語で書かれています。
EOF
  fails 'no-mix-dearu-desumasu'
  put notes.ja.md << 'EOF'
# メモ

この文書は日本語で書く。
EOF
  passes
}

case_lint_adr() {
  put docs/adr/ADR-0001-try-something.md << 'EOF'
---
status: done
date: 2026-11-17
---

# ADR-0001: Try something
EOF
  fails 'adr/status'
  drop docs/adr/ADR-0001-try-something.md
  passes
}

case_lint_adr__template() {
  local record=docs/adr/template/TPL-0001-record-decisions-as-adrs.md
  printf '\nA team edited this template record.\n' >> "$COPY/$record"
  fails 'adr/template-changed'
  run git checkout -q -- "$record"
  passes
}

case_lint_i18n() {
  put docs/guides/extra.md << 'EOF'
# Extra

A guide that has no translation yet.
EOF
  fails 'i18n/missing-translation'
  # A translation whose marker holds the hash of an older English file.
  local stale
  stale=$(printf '%064d' 0)
  put docs/guides/extra.ja.md << EOF
# 追加

まだ対訳のなかったガイドである。

<!-- i18n-source: extra.md sha256:$stale -->
EOF
  fails 'i18n/stale-translation'
  run "$make_cmd" --no-print-directory i18n-stamp
  passes
}

case_lint_agents_md() {
  local n=0
  {
    printf '# AGENTS.md\n\n'
    while [ "$n" -lt 80 ]; do
      n=$((n + 1))
      printf -- '- Rule %s.\n' "$n"
    done
  } > "$COPY/AGENTS.md"
  fails 'agents-md/too-long'
  run git checkout -q -- AGENTS.md
  passes
}

case_test_hooks() {
  # A guard that allows everything must fail the tests of the hooks.
  put .claude/hooks/guard-read.sh << 'EOF'
#!/usr/bin/env bash
exit 0
EOF
  fails 'guard-read.sh'
  run git checkout -q -- .claude/hooks/guard-read.sh
  passes
}

case_gen_check_api() {
  # A generated file that somebody edited by hand, or forgot to regenerate.
  local generated=backend/internal/facility/internal/adapter/http/api.gen.go
  printf '\n// Edited by hand.\n' >> "$COPY/$generated"
  fails 'gen/stale'
  run git checkout -q -- "$generated"
  passes
}

# The callers of an API, which make gen writes next to its server from
# x-callers of its document (TPL-0033): a list that a change of the document
# left stale, then one that does not exist, then one of a context without an
# API document.
case_gen_check_api__callers() {
  local doc=contracts/http/facility.openapi.yaml
  local generated=backend/internal/facility/internal/adapter/http/callers.gen.go
  local unwanted=backend/internal/notification/internal/adapter/http/callers.gen.go
  run sed -i.orig -e '/^  - reservation$/d' "$doc"
  fails "$generated:1: [gen/stale]"
  run git checkout -q -- "$doc"
  drop "$doc.orig"
  drop "$generated"
  fails "$doc:1: [gen/missing]"
  run git checkout -q -- "$generated"
  put "$unwanted" 'package http'
  fails "$unwanted:1: [gen/no-document]"
  drop "$unwanted"
  passes
}

# The APIs that each caller may call, which make gen writes for the units of
# infra/live/ from x-callers of the API documents (TPL-0033): a list that a
# caller taken out of x-callers left stale, then one that does not exist,
# then one of a caller that is neither web nor a context.
case_gen_check_api__apis() {
  local doc=contracts/http/facility.openapi.yaml
  local generated=infra/callers/reservation.gen.json
  local web=infra/callers/web.gen.json
  local unwanted=infra/callers/billing.gen.json
  run sed -i.orig -e '/^  - reservation$/d' "$doc"
  fails "$generated:1: [gen/stale] the generated file is not what the generator writes from x-callers of the API documents in contracts/http/"
  run git checkout -q -- "$doc"
  drop "$doc.orig"
  drop "$web"
  fails "$web:1: [gen/missing] the unit of web in infra/live/ reads from this file the APIs that it may call"
  run git checkout -q -- "$web"
  run cp "$web" "$unwanted"
  fails "$unwanted:1: [gen/no-document] nothing generates this file: billing is neither web nor a context"
  drop "$unwanted"
  passes
}

# The client of Facility in Reservation holds the operations that its
# configuration lists (TPL-0033): a list that changed without make gen leaves
# the client stale.
case_gen_check_api__operations() {
  local client=backend/internal/reservation/internal/adapter/facility
  run sed -i.orig -e 's/^    - getRoom$/    - getRoom\
    - listRooms/' "$client/oapi-codegen.yaml"
  fails "$client/client.gen.go:1: [gen/stale]"
  prints "writes from contracts/http/facility.openapi.yaml and $client/oapi-codegen.yaml."
  run git checkout -q -- "$client/oapi-codegen.yaml"
  drop "$client/oapi-codegen.yaml.orig"
  passes
}

case_gen_check_sqlc() {
  # A query that changed without `make gen`.
  local queries=backend/internal/facility/internal/adapter/postgres/queries/rooms.sql
  put "$queries" << 'EOF'
-- name: GetRoomByName :one
SELECT id, name, capacity, open_from, open_until, time_zone, created_at
FROM rooms
WHERE name = sqlc.arg(name);
EOF
  fails 'gen/stale'
  run git checkout -q -- "$queries"
  passes
}

# The architecture of the backend: one case for each rule of tools/cmd/arch.
# The rules read Go files without compiling them, so these fixtures need not
# build, and their indentation does not matter.

# The module path of the backend, which the imports of the fixtures start with.
backend_module() {
  sed -n 's/^module //p' "$COPY/backend/go.mod"
}

# A core context next to Facility: a domain layer, and its glossary.
put_core_context() {
  put backend/internal/selftest/internal/domain/visit.go << 'EOF'
// Package domain is a fixture of the self-test.
package domain

// Visit is a fixture.
type Visit struct{}
EOF
  put docs/contexts/selftest/glossary.md << 'EOF'
# Selftest glossary

| Identifier | Term | Meaning |
|---|---|---|
| `Visit` | visit | A fixture. |
EOF
  put docs/contexts/selftest/glossary.ja.md << 'EOF'
# selftest の用語集

| 識別子 | 用語 | 意味 |
|---|---|---|
| `Visit` | 訪問 | 自己テストの部品。 |
EOF
}

case_lint_arch() {
  # A test of Facility that imports the domain of another context.
  put_core_context
  local module
  module=$(backend_module)
  put backend/internal/facility/internal/app/visit_test.go << EOF
package app

import _ "$module/internal/selftest/internal/domain"
EOF
  fails 'arch/context-import'
  drop backend/internal/facility/internal/app/visit_test.go
  passes
}

case_lint_arch__module_import() {
  # A command that wires Facility, but is not cmd/facility.
  local module
  module=$(backend_module)
  put backend/cmd/report/main.go << EOF
package main

import _ "$module/internal/facility"

func main() {}
EOF
  fails 'arch/module-import'
  drop backend/cmd/report
  passes
}

case_lint_arch__platform_import() {
  local module
  module=$(backend_module)
  put backend/internal/platform/rooms/rooms.go << EOF
package rooms

import _ "$module/internal/facility/internal/app"
EOF
  fails 'arch/platform-import'
  drop backend/internal/platform/rooms
  passes
}

case_lint_arch__layer() {
  # An adapter that uses another adapter of its context.
  local module
  module=$(backend_module)
  put backend/internal/facility/internal/adapter/http/rows.go << EOF
package http

import _ "$module/internal/facility/internal/adapter/postgres"
EOF
  fails 'arch/layer'
  drop backend/internal/facility/internal/adapter/http/rows.go
  passes
}

case_lint_arch__domain_purity() {
  put_core_context
  put backend/internal/selftest/internal/domain/home.go << 'EOF'
package domain

import "os"

// Home is a fixture.
func Home() string { return os.Getenv("HOME") }
EOF
  fails 'arch/domain-purity'
  put backend/internal/selftest/internal/domain/home.go << 'EOF'
package domain

// Home is a fixture.
func Home(getenv func(string) string) string { return getenv("HOME") }
EOF
  passes
}

case_lint_arch__domain_clock() {
  put_core_context
  put backend/internal/selftest/internal/domain/late.go << 'EOF'
package domain

import "time"

// Late is a fixture.
func Late(start time.Time) bool { return time.Now().After(start) }
EOF
  fails 'arch/domain-clock'
  put backend/internal/selftest/internal/domain/late.go << 'EOF'
package domain

import "time"

// Late is a fixture.
func Late(start, now time.Time) bool { return now.After(start) }
EOF
  passes
}

case_lint_arch__route_registration() {
  # A use case that registers a route by hand, outside the API document.
  put backend/internal/facility/internal/app/export.go << 'EOF'
package app

import "net/http"

func register() {
    http.HandleFunc("/rooms/export", nil)
}
EOF
  fails 'arch/route-registration'
  drop backend/internal/facility/internal/app/export.go
  passes
}

case_lint_arch__schema_reference() {
  # A query that names the schema of its own context.
  local queries=backend/internal/facility/internal/adapter/postgres/queries/count.sql
  put "$queries" << 'EOF'
-- name: CountRooms :one
SELECT count(*) FROM facility.rooms;
EOF
  fails 'arch/schema-reference'
  put "$queries" << 'EOF'
-- name: CountRooms :one
SELECT count(*) FROM rooms;
EOF
  passes
}

case_lint_arch__glossary() {
  # An exported type that the glossary of Facility does not explain.
  put backend/internal/facility/internal/app/hold.go << 'EOF'
package app

// Hold keeps a room for a while.
type Hold struct{}
EOF
  fails 'arch/glossary'
  drop backend/internal/facility/internal/app/hold.go
  passes
}

case_lint_arch__transaction_port() {
  # A use case that reads the clock inside the function of its transaction,
  # which runs again after a conflict.
  put backend/internal/reservation/internal/app/stamp.go << 'EOF'
package app

import "context"

func (s *Reservations) stamp(ctx context.Context) error {
    return s.tx.Run(ctx, func(st Stores) error {
        _ = s.clock.Now()
        return nil
    })
}
EOF
  fails 'arch/transaction-port'
  put backend/internal/reservation/internal/app/stamp.go << 'EOF'
package app

import "context"

func (s *Reservations) stamp(ctx context.Context) error {
    now := s.clock.Now()
    return s.tx.Run(ctx, func(st Stores) error {
        _ = now
        return nil
    })
}
EOF
  passes
}

case_lint_arch__transaction_nested() {
  # A use case that starts a transaction inside the function of another one.
  put backend/internal/reservation/internal/app/twice.go << 'EOF'
package app

import "context"

func (s *Reservations) twice(ctx context.Context) error {
    return s.tx.Run(ctx, func(st Stores) error {
        return s.tx.ReadStale(ctx, func(ReadStores) error { return nil })
    })
}
EOF
  fails 'arch/transaction-nested'
  put backend/internal/reservation/internal/app/twice.go << 'EOF'
package app

import "context"

func (s *Reservations) twice(ctx context.Context) error {
    if err := s.tx.Run(ctx, func(st Stores) error { return nil }); err != nil {
        return err
    }
    return s.tx.ReadStale(ctx, func(ReadStores) error { return nil })
}
EOF
  passes
}

case_lint_arch__transaction_begin() {
  # An adapter that opens a transaction of its own, outside platform/postgres.
  put backend/internal/facility/internal/adapter/postgres/begin.go << 'EOF'
package postgres

import (
    "context"

    "github.com/jackc/pgx/v5/pgxpool"
)

func begin(ctx context.Context, pool *pgxpool.Pool) error {
    tx, err := pool.Begin(ctx)
    if err != nil {
        return err
    }
    return tx.Commit(ctx)
}
EOF
  fails 'arch/transaction-begin'
  drop backend/internal/facility/internal/adapter/postgres/begin.go
  passes
}

case_lint_arch__event_data() {
  # A use case that decodes the data of an event itself.
  put backend/internal/notification/internal/app/decode.go << EOF
package app

import (
    "encoding/json"

    "$(backend_module)/internal/platform/event"
)

func organizer(e event.Envelope) (string, error) {
    var data struct{ OrganizerEmail string }
    err := json.Unmarshal(e.Data, &data)
    return data.OrganizerEmail, err
}
EOF
  fails 'backend/internal/notification/internal/app/decode.go:11: [arch/event-data]'
  drop backend/internal/notification/internal/app/decode.go
  passes
}

case_lint_arch__actor_input() {
  # A use case that takes the room alone, without the actor who asks.
  put backend/internal/reservation/internal/app/count.go << EOF
package app

import (
    "context"

    "$(backend_module)/internal/reservation/internal/domain"
)

func (s *Reservations) CountReservations(ctx context.Context, room domain.RoomID) (int, error) {
    return 0, nil
}
EOF
  fails 'backend/internal/reservation/internal/app/count.go:9: [arch/actor-input]'
  put backend/internal/reservation/internal/app/count.go << EOF
package app

import (
    "context"

    "$(backend_module)/internal/reservation/internal/domain"
)

type CountReservationsInput struct {
    Actor domain.Actor
    Room  domain.RoomID
}

func (s *Reservations) CountReservations(ctx context.Context, in CountReservationsInput) (int, error) {
    return 0, nil
}
EOF
  # module.go hands every use case to the package usecase (arch/use-case-line).
  put backend/internal/reservation/count.go << EOF
package reservation

import (
    "$(backend_module)/internal/platform/usecase"
    "$(backend_module)/internal/reservation/internal/app"
)

var countReservations = usecase.Read((*app.Reservations).CountReservations)
EOF
  passes
}

case_lint_arch__use_case_line() {
  # A use case that module.go does not hand to the package usecase, so that it
  # writes no line of who did what.
  put backend/internal/reservation/internal/app/confirm.go << EOF
package app

import (
    "context"

    "$(backend_module)/internal/reservation/internal/domain"
)

type ConfirmReservationInput struct {
    Actor       domain.Actor
    Reservation domain.ReservationID
}

func (s *Reservations) ConfirmReservation(ctx context.Context, in ConfirmReservationInput) (Versioned, error) {
    return Versioned{}, nil
}
EOF
  fails 'backend/internal/reservation/internal/app/confirm.go:14: [arch/use-case-line]'
  # The operations call it on the use cases of app, around module.go.
  put backend/internal/reservation/internal/adapter/http/confirm.go << EOF
package http

import (
    "context"

    "$(backend_module)/internal/reservation/internal/app"
)

type confirmer struct{ reservations *app.Reservations }

func (c confirmer) confirm(ctx context.Context, in app.ConfirmReservationInput) error {
    _, err := c.reservations.ConfirmReservation(ctx, in)
    return err
}
EOF
  fails 'backend/internal/reservation/internal/adapter/http/confirm.go:12: [arch/use-case-line]'
  drop backend/internal/reservation/internal/adapter/http/confirm.go
  put backend/internal/reservation/confirm.go << EOF
package reservation

import (
    "$(backend_module)/internal/platform/usecase"
    "$(backend_module)/internal/reservation/internal/app"
)

func confirmReservation(reservations *app.Reservations) any {
    return usecase.Change(nil, "ConfirmReservation", reservations.ConfirmReservation,
        func(in app.ConfirmReservationInput, _ app.Versioned) usecase.Changed {
            return usecase.Changed{AggregateID: usecase.ID(in.Reservation)}
        })
}
EOF
  passes
}

case_lint_arch__actor_context() {
  # A use case that reads the caller of the request from its context.
  put backend/internal/reservation/internal/app/caller.go << EOF
package app

import (
    "context"

    "$(backend_module)/internal/platform/apitoken"
)

func organizer(ctx context.Context) string {
    caller, _ := apitoken.CallerFrom(ctx)
    return caller.ID
}
EOF
  fails 'backend/internal/reservation/internal/app/caller.go:6: [arch/actor-context]'
  put backend/internal/reservation/internal/app/caller.go << 'EOF'
package app

import "context"

type callerKey struct{}

func organizer(ctx context.Context) any {
    return ctx.Value(callerKey{})
}
EOF
  fails 'backend/internal/reservation/internal/app/caller.go:8: [arch/actor-context]'
  drop backend/internal/reservation/internal/app/caller.go
  passes
}

case_lint_arch__one_step() {
  # Facility, which Reservation calls, gets a client of another context: a
  # call from Reservation would wait for a second call.
  local client=backend/internal/facility/internal/adapter/notification/oapi-codegen.yaml
  put "$client" << 'EOF'
package: notification
output: client.gen.go
generate:
  client: true
  models: true
EOF
  fails "$client:1: [arch/one-step]"
  prints 'names reservation among the callers of facility'
  drop backend/internal/facility/internal/adapter/notification
  passes
}

case_lint_arch__telemetry_import() {
  # An adapter of Facility that sends its spans itself, with the exporter of
  # OTLP, instead of leaving that to platform/telemetry.
  put backend/internal/facility/internal/adapter/http/traces.go << 'EOF'
package http

import _ "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
EOF
  fails 'backend/internal/facility/internal/adapter/http/traces.go:3: [arch/telemetry-import]'
  prints 'only backend/internal/platform/ may import it'
  # The API of OpenTelemetry passes.
  put backend/internal/facility/internal/adapter/http/traces.go << 'EOF'
package http

import _ "go.opentelemetry.io/otel/trace"
EOF
  passes
}

case_lint_arch__job_in_the_unit_alone() {
  # The unit of Reservation schedules a job that the command of Reservation
  # does not list: the consumer would send each invocation to the
  # dead-letter queue.
  local jobs=infra/live/_units/contexts/reservation.jobs.json
  put "$jobs" << 'EOF'
{
  "jobs": {
    "remind-organizers": {
      "schedule": "rate(5 minutes)",
      "way": "queue"
    },
    "close-the-day": {
      "schedule": "cron(0 3 * * ? *)",
      "time_zone": "Asia/Tokyo",
      "way": "queue"
    }
  }
}
EOF
  fails "$jobs:7: [arch/job-list]"
  prints 'does not name it, so the consumer would send each of its invocations to the dead-letter queue'
  run git checkout -q -- "$jobs"
  passes
}

case_lint_arch__job_in_the_command_alone() {
  # The command of Reservation lists a job that its unit does not schedule:
  # no schedule would ever start it.
  local module
  module=$(backend_module)
  put backend/cmd/reservation/more_jobs.go << EOF
package main

import (
  "$module/internal/platform/job"
  "$module/internal/reservation"
)

var moreJobs = job.List[reservation.ConsumerDeps]{
  {Name: "close-the-day", Way: job.Queue, New: reservation.NewReminder},
}

var _ = moreJobs
EOF
  fails 'backend/cmd/reservation/more_jobs.go:9: [arch/job-list]'
  prints 'so no schedule would ever start it'
  drop backend/cmd/reservation/more_jobs.go
  passes
}

case_lint_arch__job_of_another_way() {
  # The unit of Reservation runs remind-organizers as a task of its own, and
  # the command runs it through its queue: no schedule would reach the
  # consumer, and no mode would run the job.
  local jobs=infra/live/_units/contexts/reservation.jobs.json
  run sed -i.bak 's/"way": "queue"/"way": "task"/' "$jobs"
  drop "$jobs.bak"
  fails '[arch/job-list] the job remind-organizers has the way "queue" in the list of jobs of backend/cmd/reservation, and the way "task" in infra/live/_units/contexts/reservation.jobs.json'
  run git checkout -q -- "$jobs"
  passes
}

case_lint_arch__task_without_its_mode() {
  # The command of Reservation lists a job of the way task, and its unit
  # schedules it, but no mode of the command runs it under its lock.
  local module jobs=infra/live/_units/contexts/reservation.jobs.json
  module=$(backend_module)
  put "$jobs" << 'EOF'
{
  "jobs": {
    "remind-organizers": {
      "schedule": "rate(5 minutes)",
      "way": "queue"
    },
    "close-the-day": {
      "schedule": "cron(0 3 * * ? *)",
      "time_zone": "Asia/Tokyo",
      "way": "task"
    }
  }
}
EOF
  put backend/cmd/reservation/more_jobs.go << EOF
package main

import (
  "$module/internal/platform/job"
  "$module/internal/reservation"
)

var moreJobs = job.List[reservation.ConsumerDeps]{
  {Name: "close-the-day", Way: job.Task, New: reservation.NewReminder},
}

var _ = moreJobs
EOF
  fails 'backend/cmd/reservation/more_jobs.go:9: [arch/job-lock]'
  prints 'calls no RunTask of platform/job: no mode runs the job under its lock'
  # The mode job runs the jobs of the way task through job.RunTask.
  put backend/cmd/reservation/mode_job.go << EOF
package main

import (
  "context"

  "$module/internal/platform/job"
)

func runJob(ctx context.Context, name string) error {
  return job.RunTask(ctx, "reservation", name, nil, nil, nil)
}

var _ = runJob
EOF
  passes
}

case_test_commit_msg() {
  # A script that accepts every subject must fail its tests.
  put tools/scripts/commit-msg.sh << 'EOF'
#!/usr/bin/env bash
exit 0
EOF
  fails 'commit-msg/test'
  run git checkout -q -- tools/scripts/commit-msg.sh
  passes
  # A script that never asks GitHub for the title must fail its tests.
  put tools/scripts/pr-title.sh << 'EOF'
#!/usr/bin/env bash
printf '%s\n' "${PR_TITLE:-}"
EOF
  fails 'pr-title/test'
  run git checkout -q -- tools/scripts/pr-title.sh
  passes
}

case_test_check() {
  # A script that reports nothing and never fails must fail its tests.
  put tools/scripts/check.sh << 'EOF'
#!/usr/bin/env bash
exit 0
EOF
  fails 'FAIL over-budget'
  run git checkout -q -- tools/scripts/check.sh
  passes
}

case_test_infra_findings() {
  # A script that passes the log on as it is must fail its tests.
  put tools/scripts/infra-findings.sh << 'EOF'
#!/usr/bin/env bash
cat
EOF
  fails 'FAIL network'
  run git checkout -q -- tools/scripts/infra-findings.sh
  passes
}

case_test_infra_callers() {
  # A script that finds nothing must fail its tests: the rule that let every
  # task call every API goes unseen.
  put tools/scripts/infra-callers.sh << 'EOF'
#!/usr/bin/env bash
exit 0
EOF
  fails 'FAIL services'
  run git checkout -q -- tools/scripts/infra-callers.sh
  passes
}

case_test_infra_egress() {
  # A script that finds nothing must fail its tests: the context that reaches
  # the internet goes unseen.
  put tools/scripts/infra-egress.sh << 'EOF'
#!/usr/bin/env bash
exit 0
EOF
  fails 'FAIL context'
  run git checkout -q -- tools/scripts/infra-egress.sh
  passes
}

case_test_infra_collector() {
  # A script that finds nothing must fail its tests: the task definition
  # without a collector goes unseen.
  put tools/scripts/infra-collector.sh << 'EOF'
#!/usr/bin/env bash
exit 0
EOF
  fails 'FAIL no-collector'
  run git checkout -q -- tools/scripts/infra-collector.sh
  passes
}

case_test_infra_alarms() {
  # A script that finds nothing must fail its tests: the service without its
  # alarm goes unseen.
  put tools/scripts/infra-alarms.sh << 'EOF'
#!/usr/bin/env bash
exit 0
EOF
  fails 'FAIL service'
  run git checkout -q -- tools/scripts/infra-alarms.sh
  passes
}

case_test_infra_steady() {
  # A verdict that calls every service steady must fail its tests: the
  # service that ECS rolled back goes unseen.
  put tools/scripts/infra-steady.jq '.services[] | ["steady", .serviceName, "-", "-"] | @tsv'
  fails 'FAIL rolled-back'
  run git checkout -q -- tools/scripts/infra-steady.jq
  passes
}

case_test_infra_hours() {
  # A script that takes the start of a service of any cluster must fail its
  # tests: a service of stg without its action would start with the count
  # of a service of the same name in prd.
  put tools/scripts/infra-hours.jq '.ScheduledActions[] | select(.ScheduledActionName | endswith("-start")) | [(.ResourceId | split("/") | last), .ScalableTargetAction.MinCapacity, .ScalableTargetAction.MaxCapacity] | @tsv'
  fails 'FAIL missing'
  run git checkout -q -- tools/scripts/infra-hours.jq
  passes
}

case_test_smoke_deployed() {
  # A wait that counts the mails of every reservation must fail its tests:
  # the mail of another run, or of another reservation of this one, would
  # pass for a mail that was never sent.
  put tools/scripts/smoke-deployed.jq << 'EOF'
if $ARGS.named.mode == "sent" then
  ([(.events // [])[] | .message | fromjson? | objects | select(.outcome == "succeeded") | .fact_id] | unique | length), ""
else empty end
EOF
  fails 'FAIL other'
  run git checkout -q -- tools/scripts/smoke-deployed.jq
  passes
}

case_lint_check_groups() {
  # A group that no job of CI runs: its checks would never run there.
  run sed -i.orig -e '/^          - evals$/d' .github/workflows/ci.yml
  fails 'check-groups/not-in-ci'
  # A job for a group that make does not know.
  run sed -i.orig -e 's/^          - rest$/          - remainder/' .github/workflows/ci.yml
  fails 'check-groups/unknown-group'
  run git checkout -q -- .github/workflows/ci.yml
  # A group that names a check that does not exist, and a check in two groups.
  put make/zz.mk << 'EOF'
CHECK_GROUPS += extra
CHECK_GROUP_extra := no-such-check test-evals
EOF
  fails 'check-groups/unknown-check'
  prints 'check-groups/twice'
  drop make/zz.mk
  passes
}

case_test_schema_remote() {
  # A script that runs check-jsonschema once, and says nothing of its own,
  # must fail its tests.
  put tools/scripts/schema-remote.sh << 'EOF'
#!/usr/bin/env bash
xargs check-jsonschema --schemafile "$1"
EOF
  fails 'FAIL retried'
  run git checkout -q -- tools/scripts/schema-remote.sh
  passes
}

case_lint_links() {
  put notes.md << 'EOF'
# Notes

See [the guide](missing-guide.md).
EOF
  fails 'missing-guide.md'
  put notes.md << 'EOF'
# Notes

See [the license](LICENSE).
EOF
  passes
}

# Go files outside a module are not checked, so these live in the tools module.
# This file is indented with spaces, so gofmt turns the fixtures into Go style.
put_go() {
  put "$1"
  run gofmt -w "$1"
}

good_go() {
  put_go tools/sample/sample.go << 'EOF'
// Package sample is a fixture of the self-test.
package sample

// Add returns the sum of a and b.
func Add(a, b int) int {
    return a + b
}
EOF
  put_go tools/sample/sample_test.go << 'EOF'
package sample

import "testing"

func TestAdd(t *testing.T) {
    if got := Add(1, 2); got != 3 {
        t.Fatalf("Add(1, 2) = %d, want 3", got)
    }
}
EOF
}

case_fmt_check_go() {
  good_go
  put tools/sample/sample.go << 'EOF'
// Package sample is a fixture of the self-test.
package sample

// Add returns the sum of a and b.
func Add(a,b int) int { return a+b }
EOF
  fails 'sample.go'
  good_go
  passes
}

case_lint_go() {
  good_go
  put_go tools/sample/print.go << 'EOF'
package sample

import "fmt"

// Print writes the sum of a and b.
func Print(a, b int) {
    fmt.Println(Add(a, b))
}
EOF
  fails 'forbidigo'
  drop tools/sample/print.go
  passes
}

case_lint_go__log_fields() {
  # A line that names the actor otherwise than the table of TPL-0035 does.
  good_go
  put_go tools/sample/log.go << 'EOF'
package sample

import (
    "context"
    "log/slog"
)

// Log writes who acted.
func Log(ctx context.Context, logger *slog.Logger) {
    logger.InfoContext(ctx, "acted", slog.String("user_id", "person-1"))
}
EOF
  fails 'the "user_id" key is forbidden'
  put_go tools/sample/log.go << 'EOF'
package sample

import (
    "context"
    "log/slog"
)

// Log writes who acted.
func Log(ctx context.Context, logger *slog.Logger) {
    logger.InfoContext(ctx, "acted", slog.String("actorId", "person-1"))
}
EOF
  fails 'keys should be written in snake_case'
  put_go tools/sample/log.go << 'EOF'
package sample

import (
    "context"
    "log/slog"
)

// Log writes who acted.
func Log(ctx context.Context, logger *slog.Logger) {
    logger.InfoContext(ctx, "acted", slog.String("actor_id", "person-1"))
}
EOF
  passes
}

case_test_go() {
  good_go
  put_go tools/sample/fail_test.go << 'EOF'
package sample

import "testing"

func TestFails(t *testing.T) {
    t.Fatal("the self-test expects this test to fail")
}
EOF
  fails 'TestFails'
  drop tools/sample/fail_test.go
  passes
}

good_workflow() {
  put .github/workflows/selftest.yml << 'EOF'
name: selftest
on:
  push:
    branches: [main]
permissions: {}
jobs:
  check:
    runs-on: ubuntu-24.04
    timeout-minutes: 5
    steps:
      - run: echo ok
EOF
}

case_lint_actions() {
  put .github/workflows/selftest.yml << 'EOF'
name: selftest
on:
  push:
    branches: [main]
permissions: {}
jobs:
  check:
    timeout-minutes: 5
    steps:
      - run: echo ok
EOF
  fails 'syntax-check'
  good_workflow
  passes
}

case_lint_actions_security() {
  put .github/workflows/selftest.yml << 'EOF'
name: selftest
on:
  issues:
    types: [opened]
permissions: {}
jobs:
  check:
    runs-on: ubuntu-24.04
    timeout-minutes: 5
    steps:
      - run: echo "${{ github.event.issue.title }}"
EOF
  fails 'template-injection'
  good_workflow
  passes
}

case_lint_actions_policy() {
  put .github/workflows/selftest.yml << 'EOF'
name: selftest
on:
  push:
    branches: [main]
permissions: {}
jobs:
  check:
    runs-on: ubuntu-24.04
    steps:
      - run: echo ok
EOF
  fails 'job_timeout_minutes_is_required'
  good_workflow
  passes
}

case_lint_actions_pins() {
  put .github/workflows/selftest.yml << 'EOF'
name: selftest
on:
  push:
    branches: [main]
permissions: {}
jobs:
  check:
    runs-on: ubuntu-24.04
    timeout-minutes: 5
    steps:
      - uses: actions/checkout@v5
        with:
          persist-credentials: false
EOF
  fails 'actions/checkout@v5'
  good_workflow
  passes
}

case_scan_config__dockerfile() {
  put Dockerfile 'FROM alpine:3.22'
  fails 'DS-0002'
  put Dockerfile << 'EOF'
FROM alpine:3.22
USER 65534
EOF
  passes
}

# The Dockerfile of the backend, without its USER, runs as root.
case_scan_config__backend() {
  local dockerfile
  dockerfile=$(grep -v '^USER ' "$COPY/backend/Dockerfile")
  put backend/Dockerfile "$dockerfile"
  fails 'DS-0002'
  run git checkout -- backend/Dockerfile
  passes
}

# An exception of a scanner whose last day has passed fails; one whose last
# day is to come passes, and so does one without a last day.
case_lint_scanner_exceptions() {
  put .trivyignore.yaml << 'EOF'
vulnerabilities:
  - id: CVE-2000-0001
    expired_at: 2000-01-01
    statement: A fix is on its way.
EOF
  fails '.trivyignore.yaml:3: [scanner-exceptions/expired] this exception ended on 2000-01-01'
  put .trivyignore.yaml << 'EOF'
vulnerabilities:
  - id: CVE-2000-0001
    expired_at: next week
    statement: A fix is on its way.
EOF
  fails '.trivyignore.yaml:3: [scanner-exceptions/date]'
  put .trivyignore.yaml << 'EOF'
vulnerabilities:
  - id: CVE-2000-0001
    expired_at: 2999-01-01
    statement: A fix is on its way.
misconfigurations:
  - id: AWS-0053
    statement: The one public entry.
EOF
  passes
}

# Base images pinned by digest. The Dockerfile of the backend, with the
# digests taken out, fails.
case_lint_image_pins() {
  local dockerfile
  dockerfile=$(sed 's/@sha256:[0-9a-f]*//' "$COPY/backend/Dockerfile")
  put backend/Dockerfile "$dockerfile"
  fails '[image-pins] the base image docker.io/library/golang:'
  prints '[image-pins] the base image gcr.io/distroless/'
  run git checkout -- backend/Dockerfile
  passes
  # An earlier stage, scratch, and a build argument are not images to pin.
  put Dockerfile << 'EOF'
FROM alpine:3.22@sha256:0000000000000000000000000000000000000000000000000000000000000000 AS base
FROM base AS build
FROM scratch
ARG IMAGE=base
FROM ${IMAGE}
EOF
  passes
}

case_lint_ignore_comments() {
  # A comment that turns a check off, in a new file and in one that has such
  # a comment already.
  put backend/internal/platform/sample/sample.go << 'EOF'
// Package sample is a fixture.
package sample

// Half returns half of n.
func Half(n int) int32 {
    return int32(n / 2) //nolint:gosec // The fixture silences the finding.
}
EOF
  # The directive is put together here: written out, it would be a directive
  # of this file.
  put tools/scripts/sample.sh "$(printf '#!/usr/bin/env bash\n# %s disable=SC2086\necho ok\n' shellcheck)"
  fails 'backend/internal/platform/sample/sample.go:6: [ignore-comments/not-allowed] "nolint:gosec"'
  prints 'tools/scripts/sample.sh:2: [ignore-comments/not-allowed] "shellcheck disable=SC2086"'
  drop backend/internal/platform/sample
  drop tools/scripts/sample.sh
  passes
  # A line of the file that names no comment any more, and one without a
  # reason.
  put ignore-comments.allow "$(cat "$COPY/ignore-comments.allow")
tools/scripts/files.sh | shellcheck disable=SC2086 | The fixture names a comment that the file does not hold.
tools/init/main.go | nolint:gosec |"
  fails '[ignore-comments/unused-allowance] tools/scripts/files.sh holds no "shellcheck disable=SC2086"'
  prints '[ignore-comments/allowance-format]'
}

case_scan_config__terraform() {
  put infra/modules/sample/main.tf << 'EOF'
resource "aws_security_group" "ssh" {
  name        = "ssh"
  description = "SSH from anywhere"

  ingress {
    description = "SSH"
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
}
EOF
  fails 'AWS-0107'
  put infra/modules/sample/main.tf << 'EOF'
variable "name" {
  description = "The name of the sample."
  type        = string
}
EOF
  passes
}

# A module that passes every rule of tflint, and its README.
good_module() {
  put infra/modules/sample/versions.tf << 'EOF'
terraform {
  required_version = ">= 1.15"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}
EOF
  put infra/modules/sample/variables.tf << 'EOF'
variable "ami" {
  description = "The AMI of the instance."
  type        = string
}
EOF
  put infra/modules/sample/outputs.tf << 'EOF'
output "id" {
  description = "The ID of the instance."
  value       = aws_instance.web.id
}
EOF
  put infra/modules/sample/main.tf << 'EOF'
resource "aws_instance" "web" {
  ami           = var.ami
  instance_type = "t3.micro"
}
EOF
}

case_fmt_check_terraform() {
  good_module
  put infra/modules/sample/variables.tf << 'EOF'
variable "ami" {
description = "The AMI of the instance."
type = string
}
EOF
  fails 'infra/modules/sample/variables.tf:1: [terraform fmt]'
  good_module
  passes
}

case_validate_live() {
  local gone
  # Stand-ins for Terraform and Terragrunt, which would download the
  # providers. This Terragrunt fails in working data that an earlier run left
  # half initialized, as the real one does. The Makefile puts the pinned tools
  # in front of the PATH of its environment, so the stand-ins come first only
  # when make takes the PATH from its command line.
  put bin/terraform '#!/bin/sh'
  put bin/terragrunt << 'EOF'
#!/bin/sh
if [ -e "$TG_DOWNLOAD_DIR/half-initialized" ]; then
  echo "there is no package cached in .terraform/providers" >&2
  exit 1
fi
EOF
  run chmod +x bin/terraform bin/terragrunt
  stood_in() {
    (cd "$COPY" && "$make_cmd" --no-print-directory "$TARGET" "PATH=$COPY/bin:$PATH") > "$OUT" 2>&1
    STATUS=$?
    LAST="make $TARGET with stand-ins for Terraform and Terragrunt"
  }
  # A run that a time limit killed: its mark names a process that is gone.
  true &
  gone=$!
  wait "$gone"
  put .cache/terragrunt/offline/prd/unfinished "$gone"
  put .cache/terragrunt/offline/prd/.terragrunt-cache/half-initialized ''
  stood_in
  [ "$STATUS" -eq 0 ] || report "expected $LAST to start from clean working data and pass, but it failed"
  # Working data that is broken without a mark fails one run, which leaves
  # its mark, and the next run starts clean.
  put .cache/terragrunt/offline/prd/.terragrunt-cache/half-initialized ''
  stood_in
  [ "$STATUS" -ne 0 ] || report "expected $LAST to fail in broken working data, but it passed"
  prints 'there is no package cached in .terraform/providers'
  stood_in
  [ "$STATUS" -eq 0 ] || report "expected $LAST to pass after a run that failed, but it failed"
}

case_fmt_check_terragrunt() {
  put infra/live/stg/sample/terragrunt.hcl << 'EOF'
terraform {
    source = "../../../modules/sample"
}
EOF
  fails 'infra/live/stg/sample/terragrunt.hcl:1: [terragrunt hcl fmt]'
  put infra/live/stg/sample/terragrunt.hcl << 'EOF'
terraform {
  source = "../../../modules/sample"
}
EOF
  passes
}

case_lint_terraform() {
  good_module
  put infra/modules/sample/main.tf << 'EOF'
resource "aws_instance" "web" {
  ami           = var.ami
  instance_type = "t1.2xlarge"
}
EOF
  fails 'aws_instance_invalid_type'
  good_module
  passes
}

case_lint_terraform_docs() {
  good_module
  put infra/modules/sample/README.md << 'EOF'
# Sample

<!-- BEGIN_TF_DOCS -->
<!-- END_TF_DOCS -->
EOF
  fails 'infra/modules/sample/README.md:1: [terraform-docs]'
  run "$make_cmd" --no-print-directory gen-terraform-docs
  passes
}

# A check-all target, cheap and offline for a module without providers.
case_validate_terraform() {
  put infra/modules/plain/main.tf << 'EOF'
output "name" {
  description = "The name."
  value       = var.name
}
EOF
  fails 'Reference to undeclared input variable'
  put infra/modules/plain/variables.tf << 'EOF'
variable "name" {
  description = "The name."
  type        = string
}
EOF
  passes
}

# A run that was killed left the lock file that `terraform init` had made,
# with the mark of the run. A lock file without the mark is the module's own.
case_validate_terraform__lock() {
  put infra/modules/plain/main.tf '# A module without providers.'
  put infra/modules/plain/.terraform.lock.hcl '# Left by a run that was killed.'
  put .cache/terraform/data/infra/modules/plain.made-lock ''
  passes
  [ ! -e "$COPY/infra/modules/plain/.terraform.lock.hcl" ] \
    || report "expected $LAST to remove the lock file that a killed run left, but the file is there"
  [ ! -e "$COPY/.cache/terraform/data/infra/modules/plain.made-lock" ] \
    || report "expected $LAST to remove its mark, but the mark is there"
  put infra/modules/plain/.terraform.lock.hcl '# Kept by the module.'
  passes
  [ -e "$COPY/infra/modules/plain/.terraform.lock.hcl" ] \
    || report "expected $LAST to keep the lock file of the module, but the file is gone"
}

case_lint_infra_live() {
  run mkdir -p infra/live/stg/cache
  run cp infra/live/stg/network/terragrunt.hcl infra/live/stg/cache/terragrunt.hcl
  fails 'infra/live/stg/cache/terragrunt.hcl:1: [infra-live] the unit has no definition'
  prints 'prd has no unit cache: every environment has the same units'
  put infra/live/_units/cache.hcl << 'EOF'
terraform {
  source = "${get_repo_root()}/infra/modules//network"
}
EOF
  run mkdir -p infra/live/prd/cache
  run cp infra/live/stg/network/terragrunt.hcl infra/live/prd/cache/terragrunt.hcl
  passes
}

# An environment that sets a key of its own, and a context without a unit.
case_lint_infra_live__environment() {
  printf '\nlocals {\n  only_here = true\n}\n' >> "$COPY/infra/live/prd/env.hcl"
  fails 'infra/live/stg/env.hcl:1: [infra-live] the key only_here of infra/live/prd/env.hcl is missing'
  run git checkout -q -- infra/live/prd/env.hcl
  run mkdir -p backend/cmd/billing
  put backend/cmd/billing/main.go 'package main'
  fails 'infra/live/system.hcl:1: [infra-live] the context billing of backend/cmd/ is not in'
  drop backend/cmd/billing
  passes
}

case_validate_terraform__test() {
  put infra/modules/plain/variables.tf << 'EOF'
variable "name" {
  description = "The name."
  type        = string
}
EOF
  put infra/modules/plain/main.tf << 'EOF'
output "greeting" {
  description = "The greeting."
  value       = "hello ${var.name}"
}
EOF
  put infra/modules/plain/tests/plain.tftest.hcl << 'EOF'
variables {
  name = "world"
}

run "greets" {
  command = plan

  assert {
    condition     = output.greeting == "bye world"
    error_message = "The greeting must greet."
  }
}
EOF
  fails 'infra/modules/plain/tests/plain.tftest.hcl:9: [terraform test] run "greets": Test assertion failed: The greeting must greet.'
  put infra/modules/plain/tests/plain.tftest.hcl << 'EOF'
variables {
  name = "world"
}

run "greets" {
  command = plan

  assert {
    condition     = output.greeting == "hello world"
    error_message = "The greeting must greet."
  }
}
EOF
  passes
}

case_lint_sql() {
  put db/schema.sql << 'EOF'
CREATE TABLE rooms (
    id uuid DEFAULT uuidv7() PRIMARY KEY,
    name varchar(100) NOT NULL
);
EOF
  fails 'db/schema.sql:3: [prefer-text-field]'
  put db/schema.sql << 'EOF'
CREATE TABLE rooms (
    id uuid DEFAULT uuidv7() PRIMARY KEY,
    name text NOT NULL
);

CREATE INDEX rooms_name_idx ON rooms (name);
EOF
  passes
}

# The checks below are in check-all. They use the PostgreSQL of `make db-up`
# (or start it), and work in scratch databases of their own.
facility_postgres=backend/internal/facility/internal/adapter/postgres

# A table of rooms with an id and the given columns.
rooms_schema() {
  local columns='' column
  for column in "$@"; do
    columns="$columns    $column,"$'\n'
  done
  put "$facility_postgres/schema.sql" << EOF
CREATE TABLE rooms (
    id uuid NOT NULL,
${columns}    CONSTRAINT rooms_pkey PRIMARY KEY (id)
);
EOF
}

case_lint_sql_plan() {
  rooms_schema 'capacity integer NOT NULL'
  run git add "$facility_postgres/schema.sql"
  commit 'make the schema of the base small'
  passes CHECK_BASE=HEAD
  rooms_schema 'capacity integer NOT NULL' 'floor integer'
  passes CHECK_BASE=HEAD
  rooms_schema 'capacity integer NOT NULL' 'floor integer NOT NULL'
  fails '.cache/sql-plan/facility.sql:1: [adding-required-field]' CHECK_BASE=HEAD
  prints "$facility_postgres/schema.sql"
  rooms_schema 'capacity bigint NOT NULL'
  fails '[changing-column-type]' CHECK_BASE=HEAD
  # A dangerous statement that a person reviewed is let through by a line in
  # the allowance file of the context, and only while the plan holds it.
  rooms_schema 'capacity integer NOT NULL' 'floor integer NOT NULL'
  put "$facility_postgres/schema-changes.allow" 'adding-required-field | ALTER TABLE rooms ADD COLUMN floor integer NOT NULL | the table is empty in every environment'
  passes CHECK_BASE=HEAD
  put "$facility_postgres/schema-changes.allow" 'adding-required-field | ALTER TABLE rooms ADD COLUMN floor integer NOT NULL'
  fails '[sql-plan/allowance-format]' CHECK_BASE=HEAD
  rooms_schema 'capacity integer NOT NULL' 'floor integer'
  put "$facility_postgres/schema-changes.allow" 'adding-required-field | ALTER TABLE rooms ADD COLUMN floor integer NOT NULL | the table is empty in every environment'
  fails '[sql-plan/unused-allowance]' CHECK_BASE=HEAD
  drop "$facility_postgres/schema-changes.allow"
  # Without a base (no origin/main in the copy), nothing is compared.
  passes
}

case_lint_sqlc() {
  local queries="$facility_postgres/queries/selftest.sql"
  put "$queries" << 'EOF'
-- name: CountLargeRooms :one
SELECT count(*) FROM rooms WHERE capacity > 'many';
EOF
  fails "$queries:1: [sqlc/db-prepare] CountLargeRooms:"
  put "$queries" << 'EOF'
-- name: ClearRooms :exec
DELETE FROM rooms;
EOF
  fails "$queries:1: [no-unfiltered-write] ClearRooms:"
  put "$queries" << 'EOF'
-- name: CountLargeRooms :one
SELECT count(*) FROM rooms WHERE capacity > sqlc.arg(capacity);
EOF
  passes
}

case_lint_db_docs() {
  printf '\nCREATE TABLE seats (id uuid PRIMARY KEY);\n' >> "$COPY/$facility_postgres/schema.sql"
  fails '[tbls/requireTableComment] facility.seats: table comment required.'
  prints '[tbls/requireColumnComment] facility.seats.id: column comment required.'
  printf "COMMENT ON TABLE seats IS 'Seats.';\nCOMMENT ON COLUMN seats.id IS 'The id.';\n" \
    >> "$COPY/$facility_postgres/schema.sql"
  fails 'docs/generated/db/facility/README.md:1: [gen/stale]'
  run "$make_cmd" --no-print-directory gen-db-docs
  passes
}

# A small API document that passes. $1: "no-root" leaves out the security
# requirement of the root. $2: a security requirement of getRoom, as YAML in
# flow style, such as "[]"; nothing leaves it out. $3: "no-401" leaves out
# the answer 401 of getRoom.
# $4: the version of OpenAPI, 3.1.0 unless given.
# Its callers, at its end so that the lines above keep their numbers, are
# those of the document that it replaces (TPL-0033).
good_openapi() {
  local root="
security:
  - bearer: []" operation="" unauthorized='
        "401":
          description: The request has no valid token.
          headers:
            WWW-Authenticate:
              required: true
              schema:
                type: string
          content:
            application/problem+json:
              schema:
                type: object'
  if [ "${1:-}" = no-root ]; then
    root=""
  fi
  if [ -n "${2:-}" ]; then
    operation="
      security: $2"
  fi
  if [ "${3:-}" = no-401 ]; then
    unauthorized=""
  fi
  put contracts/http/facility.openapi.yaml << EOF
openapi: ${4:-3.1.0}
info:
  title: Facility API
  version: 1.0.0
  description: Rooms.
  license:
    name: MIT-0
    identifier: MIT-0
servers:
  - url: https://facility.internal$root
tags:
  - name: rooms
    description: Rooms.
paths:
  /rooms/{roomId}:
    get:
      operationId: getRoom
      summary: Get a room
      tags:
        - rooms$operation
      parameters:
        - name: roomId
          in: path
          required: true
          schema:
            type: string
            format: uuid
      responses:
        "200":
          description: The room.
          content:
            application/json:
              schema:
                type: object$unauthorized
        "404":
          description: There is no such room.
          content:
            application/problem+json:
              schema:
                type: object
components:
  securitySchemes:
    bearer:
      type: http
      scheme: bearer
x-callers:
  - web
  - reservation
EOF
}

case_lint_contracts__openapi() {
  good_openapi
  run sed -i.orig -e 's|application/problem+json|application/json|' contracts/http/facility.openapi.yaml
  fails 'rule/problem-details-only'
  good_openapi
  run sed -i.orig -e '/operationId: getRoom/d' contracts/http/facility.openapi.yaml
  fails 'operation-operationId'
  drop contracts/http/facility.openapi.yaml.orig
  good_openapi
  passes
}

# The token of a caller (TPL-0030): the requirement at the root, the
# requirement of every operation that the document does not mark as open,
# and the answer 401 of each operation that needs a token.
case_lint_contracts__tokens() {
  good_openapi no-root
  fails 'contracts/http/facility.openapi.yaml:1: [rule/token-required]'
  # Without a requirement at the root, an operation without one of its own.
  prints '[security-defined] Every operation should have security defined on it or on the root level.'
  # An operation that neither needs the token nor is open: optional security
  # ({}), and a requirement of another scheme.
  good_openapi '' '[{}]'
  fails 'contracts/http/facility.openapi.yaml:23: [rule/token-requirement]'
  good_openapi '' '[{other: []}]'
  fails 'contracts/http/facility.openapi.yaml:23: [rule/token-requirement]'
  # No answer 401, where the operation takes the requirement of the root, and
  # where it names the requirement itself.
  good_openapi '' '' no-401
  fails 'contracts/http/facility.openapi.yaml:30: [rule/token-answer]'
  good_openapi '' '[{bearer: []}]' no-401
  fails 'contracts/http/facility.openapi.yaml:31: [rule/token-answer]'
  # An operation that the document marks as open needs neither.
  good_openapi '' '[]' no-401
  passes
  good_openapi '' '[{bearer: []}]'
  passes
  good_openapi
  passes
  # The rules are those of OpenAPI 3.1: a document of another version would
  # pass without them.
  good_openapi no-root '' '' 3.0.3
  fails 'contracts/http/facility.openapi.yaml:1: [rule/openapi-3-1]'
}

# Who may call an API (TPL-0033): the root of its document has x-callers, a
# list of at least one name, each name is web or a context of the
# repository, a directory of backend/internal/, other than the context of the
# document, and no name comes twice. Each case changes the real document of
# Facility, whose list is web and reservation.
case_lint_contracts__callers() {
  local doc=contracts/http/facility.openapi.yaml list last
  list=$(grep -n '^x-callers:$' "$COPY/$doc" | cut -d : -f 1)
  last=$(grep -n '^  - reservation$' "$COPY/$doc" | cut -d : -f 1)
  [ -n "$list" ] && [ -n "$last" ] || die "$doc has no list of web and reservation"
  run sed -i.orig -e '/^x-callers:$/,/^  - reservation$/d' "$doc"
  fails "$doc:1: [callers/required] the document names no callers"
  run git checkout -q -- "$doc"
  run sed -i.orig -e 's/^x-callers:$/x-callers: []/' -e '/^  - web$/d' -e '/^  - reservation$/d' "$doc"
  fails "$doc:$list: [callers/required]"
  run git checkout -q -- "$doc"
  run sed -i.orig -e 's/^  - reservation$/  - billing/' "$doc"
  fails "$doc:$last: [callers/unknown]"
  run git checkout -q -- "$doc"
  run sed -i.orig -e 's/^  - reservation$/  - facility/' "$doc"
  fails "$doc:$last: [callers/own]"
  run git checkout -q -- "$doc"
  run sed -i.orig -e 's/^  - reservation$/  - web/' "$doc"
  fails "$doc:$last: [callers/duplicate]"
  run git checkout -q -- "$doc"
  # A context without an API document may call one.
  run sed -i.orig -e 's/^  - reservation$/  - notification/' "$doc"
  passes
  run git checkout -q -- "$doc"
  drop "$doc.orig"
  passes
}

# The callers that a document names agree with the clients of its API
# (TPL-0033): Reservation has a client of Facility, generated from the
# document of Facility, and the frontend imports the types of both APIs.
case_lint_callers() {
  local facility=contracts/http/facility.openapi.yaml
  local reservation=contracts/http/reservation.openapi.yaml
  local client=backend/internal/reservation/internal/adapter/facility/oapi-codegen.yaml
  local clients=frontend/src/lib/api/server/clients.ts import web
  import=$(grep -n 'from "../facility.gen"' "$COPY/$clients" | cut -d : -f 1)
  web=$(grep -n '^  - web$' "$COPY/$reservation" | cut -d : -f 1)
  [ -n "$import" ] && [ -n "$web" ] || die "$clients imports no types of Facility, or $reservation names no web"
  # A context that calls an API that does not name it.
  run sed -i.orig -e '/^  - reservation$/d' "$facility"
  fails "$client:1: [callers/not-named] reservation has a client of the API of facility"
  prints "Fix: add reservation to x-callers of $facility"
  run git checkout -q -- "$facility"
  # The frontend, which imports the types of an API that does not name web.
  run sed -i.orig -e '/^  - web$/d' "$facility"
  fails "$clients:$import: [callers/not-named]"
  run git checkout -q -- "$facility"
  # A context named without a client: Notification calls no API.
  run sed -i.orig -e '/^  - web$/{p;s/web/notification/;}' "$reservation"
  fails "$reservation:$((web + 1)): [callers/no-client] x-callers names notification"
  run git checkout -q -- "$reservation"
  # web named by an API that no module of the frontend calls.
  web=$(grep -n '^  - web$' "$COPY/$facility" | cut -d : -f 1)
  sed -e '/^  - reservation$/d' "$COPY/$facility" > "$COPY/contracts/http/billing.openapi.yaml"
  fails "contracts/http/billing.openapi.yaml:$web: [callers/no-client] x-callers names web, and no module of frontend/src/ imports"
  drop contracts/http/billing.openapi.yaml
  drop "$facility.orig"
  drop "$reservation.orig"
  passes
}

# The operations that each client lists (TPL-0033): Reservation lists
# getRoom in the configuration of its client of Facility, and the frontend
# lists the operations of each API in frontend/src/lib/api/. A list that
# names an operation that the document does not have, a client without a
# list, and types that the frontend imports without a list fail.
case_lint_callers__operations() {
  local client=backend/internal/reservation/internal/adapter/facility/oapi-codegen.yaml
  local list=frontend/src/lib/api/facility.operations.yaml
  local rooms=frontend/src/features/facility/server/rooms.ts entry import
  entry=$(grep -n '^    - getRoom$' "$COPY/$client" | cut -d : -f 1)
  [ -n "$entry" ] || die "$client lists no getRoom"
  run sed -i.orig -e 's/^    - getRoom$/    - getRooms/' "$client"
  fails "$client:$entry: [callers/unknown-operation] include-operation-ids lists \"getRooms\""
  prints 'Fix: write the operationId as contracts/http/facility.openapi.yaml has it'
  run git checkout -q -- "$client"
  run sed -i.orig -e '/^output-options:$/,$d' "$client"
  fails "$client:1: [callers/no-list] reservation has a client of the API of facility"
  run git checkout -q -- "$client"
  entry=$(grep -n '^  - getRoom$' "$COPY/$list" | cut -d : -f 1)
  [ -n "$entry" ] || die "$list lists no getRoom"
  run sed -i.orig -e 's/^  - getRoom$/  - getRooms/' "$list"
  fails "$list:$entry: [callers/unknown-operation]"
  drop "$list.orig"
  run git checkout -q -- "$list"
  import=$(grep -n 'from "@/lib/api/facility.gen"' "$COPY/$rooms" | cut -d : -f 1)
  [ -n "$import" ] || die "$rooms imports no types of Facility"
  drop "$list"
  fails "$rooms:$import: [callers/no-list] the frontend imports the types of the API of facility"
  run git checkout -q -- "$list"
  drop "$client.orig"
  passes
}

# A small API document. $1: info.version. $2: the request property floor, as
# "optional", "required", or nothing. $3: "no-name" leaves the response
# property name out. $4: "pattern" gives the request property name a pattern.
sample_openapi() {
  local floor='' pattern='' required='[name]' returned='[id, name]' name="
                  name:
                    type: string"
  case "${2:-}" in
    optional | required)
      floor="
                floor:
                  type: integer"
      ;;
  esac
  if [ "${2:-}" = required ]; then
    required='[name, floor]'
  fi
  if [ "${3:-}" = no-name ]; then
    returned='[id]'
    name=''
  fi
  if [ "${4:-}" = pattern ]; then
    pattern="
                  pattern: ^[a-z]*\$"
  fi
  put contracts/http/sample.openapi.yaml << EOF
openapi: 3.1.0
info:
  title: Sample API
  version: $1
paths:
  /rooms:
    post:
      operationId: registerRoom
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: $required
              properties:
                name:
                  type: string$pattern$floor
      responses:
        "201":
          description: The room.
          content:
            application/json:
              schema:
                type: object
                required: $returned
                properties:
                  id:
                    type: string$name
EOF
}

case_lint_contracts_breaking() {
  sample_openapi 0.1.0
  # A document that is new since the base has nothing to compare with.
  passes CHECK_BASE=HEAD
  run git add contracts/http/sample.openapi.yaml
  commit 'add the sample API'
  sample_openapi 0.1.0 '' no-name
  fails 'contracts/http/sample.openapi.yaml:1: [response-required-property-removed] POST /rooms:' CHECK_BASE=HEAD
  sample_openapi 0.1.0 required
  fails 'contracts/http/sample.openapi.yaml:19: [new-required-request-property] POST /rooms:' CHECK_BASE=HEAD
  prints 'docs/guides/api-changes.md'
  # A patch version does not allow a breaking change; below 1.0, a minor one does.
  sample_openapi 0.1.1 required
  fails 'new-required-request-property' CHECK_BASE=HEAD
  sample_openapi 0.2.0 required
  passes CHECK_BASE=HEAD
  sample_openapi 0.1.0 optional
  passes CHECK_BASE=HEAD
  # A change that oasdiff rates as a warning needs the raised version too.
  sample_openapi 0.1.0 '' '' pattern
  fails 'contracts/http/sample.openapi.yaml:19: [request-property-pattern-added] POST /rooms:' CHECK_BASE=HEAD
  sample_openapi 0.2.0 '' '' pattern
  passes CHECK_BASE=HEAD
  # Without a base (no origin/main in the copy), nothing is compared.
  sample_openapi 0.1.0 required
  passes
}

# A document of its own, next to the real ones, which refer to each other: in
# place of reservation.asyncapi.yaml, it would leave the references of
# notification.asyncapi.yaml unresolved.
good_asyncapi() {
  put contracts/events/sample.asyncapi.yaml << 'EOF'
asyncapi: 3.0.0
info:
  title: Reservation events
  version: 1.0.0
  description: The events that the reservation context publishes.
  license:
    name: MIT-0
    url: https://spdx.org/licenses/MIT-0.html
defaultContentType: application/cloudevents+json
channels:
  reservationConfirmed:
    address: reservation.confirmed
    messages:
      reservationConfirmed:
        $ref: "#/components/messages/ReservationConfirmed"
operations:
  sendReservationConfirmed:
    action: send
    channel:
      $ref: "#/channels/reservationConfirmed"
    messages:
      - $ref: "#/channels/reservationConfirmed/messages/reservationConfirmed"
components:
  messages:
    ReservationConfirmed:
      name: ReservationConfirmed
      payload:
        type: object
        required: [reservationId]
        properties:
          reservationId:
            type: string
            format: uuid
EOF
}

case_lint_contracts__asyncapi() {
  good_asyncapi
  # AsyncAPI 3.0 knows only send and receive.
  run sed -i.orig -e 's|action: send|action: publish|' contracts/events/sample.asyncapi.yaml
  fails 'contracts/events/sample.asyncapi.yaml:18: [struct]'
  drop contracts/events/sample.asyncapi.yaml.orig
  good_asyncapi
  passes
}

# The event schemas of Reservation, which pass as they are.
events_dir=contracts/events/reservation
confirmed=$events_dir/ReservationConfirmed.v1.json
cancelled=$events_dir/ReservationCancelled.v1.json

case_lint_events() {
  # A property without a description.
  run sed -i.orig -e '/"description": "The number of people/d' "$confirmed"
  fails "$confirmed:28: [events/description] the property attendees at /properties/attendees has no description"
  run git checkout -- "$confirmed"
  drop "$confirmed.orig"
  passes
}

case_lint_events__file_name() {
  # A name that is not in UpperCamelCase. (One that differs from an existing
  # file only in case would be that file on macOS.)
  run cp "$cancelled" "$events_dir/reservation-moved.v1.json"
  fails "$events_dir/reservation-moved.v1.json:1: [events/file-name]"
  drop "$events_dir/reservation-moved.v1.json"
  passes
}

case_lint_events__compile() {
  run sed -i.orig -e 's/"type": "integer"/"type": "integr"/' "$confirmed"
  fails "$confirmed:30: [events/compile] the schema breaks the rules of JSON Schema 2020-12 at /properties/attendees/type"
  run git checkout -- "$confirmed"
  drop "$confirmed.orig"
  passes
}

case_lint_events__examples() {
  # An example that breaks a bound, then one that breaks a format.
  run sed -i.orig -e 's/"attendees": 4/"attendees": 0/' "$confirmed"
  fails "$confirmed:47: [events/examples] example 0 does not match the schema at /attendees"
  run git checkout -- "$confirmed"
  run sed -i.orig -e 's/"startsAt": "2026-11-20T01:00:00Z"/"startsAt": "tomorrow"/' "$confirmed"
  fails "$confirmed:45: [events/examples] example 0 does not match the schema at /startsAt"
  run git checkout -- "$confirmed"
  drop "$confirmed.orig"
  passes
}

case_lint_events__closed() {
  run sed -i.orig -e 's/"type": "object",/"type": "object", "additionalProperties": false,/' "$confirmed"
  fails "$confirmed:5: [events/closed]"
  run git checkout -- "$confirmed"
  drop "$confirmed.orig"
  passes
}

# The line of the message of the event of Reservation in its AsyncAPI document,
# which a finding about the message names.
message_line() {
  grep -n "^      name: reservation\.$1\.v1\$" "$COPY/contracts/events/reservation.asyncapi.yaml" | cut -d : -f 1
}

case_lint_events__asyncapi() {
  local line
  line=$(message_line ReservationCancelled)
  # A schema that no message refers to: a copy of ReservationCancelled under
  # another name.
  local moved=$events_dir/ReservationMoved.v1.json
  sed -e 's/"title": "ReservationCancelled"/"title": "ReservationMoved"/' "$COPY/$cancelled" | put "$moved"
  fails "$moved:1: [events/asyncapi] no message of contracts/events/reservation.asyncapi.yaml is named reservation.ReservationMoved.v1"
  drop "$moved"
  # A message whose payload refers to another schema.
  run sed -i.orig -e 's|: ./reservation/ReservationCancelled.v1.json|: ./reservation/ReservationConfirmed.v1.json|' \
    contracts/events/reservation.asyncapi.yaml
  fails "contracts/events/reservation.asyncapi.yaml:$line: [events/asyncapi] the message reservation.ReservationCancelled.v1 does not refer"
  run git checkout -- contracts/events/reservation.asyncapi.yaml
  drop contracts/events/reservation.asyncapi.yaml.orig
  passes
}

# An operation that receives a message that the channel of the publisher does
# not have.
case_lint_events__subscription() {
  run sed -i.orig -e 's|/messages/reservationCancelled"|/messages/reservationMoved"|' contracts/events/notification.asyncapi.yaml
  fails '[events/subscription] the operation receiveReservationCancelled receives no event of a publisher'
  run git checkout -- contracts/events/notification.asyncapi.yaml
  drop contracts/events/notification.asyncapi.yaml.orig
  passes
}

# A consumer of personal data that does not say how long it keeps the data,
# then one that says it without a number.
case_lint_events__retention() {
  local consumer=contracts/events/notification.asyncapi.yaml
  run sed -i.orig -e '/^x-personal-data-retention-days:/d' "$consumer"
  fails "$consumer:1: [events/retention] the context receives reservation.ReservationCancelled.v1, which holds personal data at /properties/organizerEmail"
  run git checkout -- "$consumer"
  run sed -i.orig -e 's/^\(x-personal-data-retention-days:\) .*/\1 two weeks/' "$consumer"
  fails '[events/retention] x-personal-data-retention-days is not a number of days'
  run git checkout -- "$consumer"
  drop "$consumer.orig"
  passes
}

# A subscription that somebody edited by hand, then one that does not exist,
# then one whose context receives nothing: Facility, which only publishes.
case_gen_check_events() {
  local generated=infra/subscriptions/notification.gen.json
  local unwanted=infra/subscriptions/facility.gen.json
  run sed -i.orig -e 's/ReservationCancelled.v1/ReservationCancelled.v2/' "$generated"
  fails "$generated:1: [gen/stale]"
  drop "$generated.orig"
  drop "$generated"
  fails 'contracts/events/notification.asyncapi.yaml:1: [gen/missing]'
  run git checkout -q -- "$generated"
  run cp "$generated" "$unwanted"
  fails "$unwanted:1: [gen/no-document]"
  drop "$unwanted"
  passes
}

# The map of the edges between the contexts, which make gen writes from the
# lists of the clients and from the AsyncAPI documents (TPL-0033): a map that
# an operation added to a list left stale, then a line of it edited by hand,
# then a map that does not exist. Each finding names the first line that
# differs.
case_gen_check_edges() {
  local map=docs/generated/edges.md
  local client=backend/internal/reservation/internal/adapter/facility/oapi-codegen.yaml
  local line row
  line=$(grep -n '^    n_reservation -->' "$COPY/$map" | cut -d : -f 1)
  row=$(grep -nxF "| web | facility | \`getRoom\` |" "$COPY/$map" | cut -d : -f 1)
  run sed -i.orig -e 's/^    - getRoom$/    - getRoom\
    - listRooms/' "$client"
  fails "$map:$line: [gen/stale] the map is not what make gen writes"
  run git checkout -q -- "$client"
  drop "$client.orig"
  run sed -i.orig -e "${row}s/getRoom/getRooms/" "$map"
  fails "$map:$row: [gen/stale]"
  run git checkout -q -- "$map"
  drop "$map.orig"
  drop "$map"
  fails "$map:1: [gen/missing] the map of the edges between the contexts does not exist"
  run git checkout -q -- "$map"
  passes
}

# A version that a consumer no longer receives leaves the map stale, and make
# gen takes it out.
case_gen_check_edges__events() {
  local map=docs/generated/edges.md
  local consumer=contracts/events/notification.asyncapi.yaml
  local line
  line=$(grep -n '^    n_reservation -\.->' "$COPY/$map" | cut -d : -f 1)
  run sed -i.orig -e '/^  receiveReservationCancelled:$/,$d' "$consumer"
  fails "$map:$line: [gen/stale]"
  run "$make_cmd" --no-print-directory gen-edges
  passes
  if grep -qF 'reservation.ReservationCancelled.v1' "$COPY/$map"; then
    die "make gen-edges left reservation.ReservationCancelled.v1 in $map"
  fi
}

case_lint_events__envelope() {
  local confirmed_line cancelled_line
  confirmed_line=$(message_line ReservationConfirmed)
  cancelled_line=$(message_line ReservationCancelled)
  # An envelope that does not require sequence, then one without factid.
  run sed -i.orig -e 's/, sequence, factid, data]/, factid, data]/' contracts/events/reservation.asyncapi.yaml
  fails "contracts/events/reservation.asyncapi.yaml:$confirmed_line: [events/envelope] the envelope of the message reservation.ReservationConfirmed.v1 does not define and require sequence"
  run git checkout -- contracts/events/reservation.asyncapi.yaml
  run sed -i.orig -e '/^        factid:$/,/^        traceparent:$/{' -e '/^        traceparent:$/!d' -e '}' \
    contracts/events/reservation.asyncapi.yaml
  fails "contracts/events/reservation.asyncapi.yaml:$cancelled_line: [events/envelope] the envelope of the message reservation.ReservationCancelled.v1 does not define and require factid"
  run git checkout -- contracts/events/reservation.asyncapi.yaml
  drop contracts/events/reservation.asyncapi.yaml.orig
  passes
}

# A change to the AsyncAPI document alone checks the schemas, which depend on it.
case_lint_events__scope() {
  run sed -i.orig -e 's|name: reservation.ReservationCancelled.v1|name: reservation.ReservationCanceled.v1|' \
    contracts/events/reservation.asyncapi.yaml
  drop contracts/events/reservation.asyncapi.yaml.orig
  fails "$cancelled:1: [events/asyncapi]" CHECK_SCOPE=changed CHECK_BASE=HEAD
  run git checkout -- contracts/events/reservation.asyncapi.yaml
  passes CHECK_SCOPE=changed CHECK_BASE=HEAD
}

# A small event schema. $1: the required properties. $2: the type of the
# property floor, or "none" to leave it out. $3: more properties, each after a
# comma. $4: the description of the event.
sample_event() {
  local floor=''
  if [ "$2" != none ]; then
    floor=",
    \"floor\": { \"description\": \"The floor of the room.\", \"type\": \"$2\" }"
  fi
  put contracts/events/sample/RoomCleaned.v1.json << EOF
{
  "\$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "RoomCleaned",
  "description": "${4:-A room was cleaned.}",
  "type": "object",
  "required": $1,
  "properties": {
    "roomId": { "description": "The id of the room.", "type": "string", "format": "uuid" }$floor${3:-}
  },
  "examples": [{ "roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f", "floor": 2 }]
}
EOF
}

case_lint_events_breaking() {
  local sample=contracts/events/sample/RoomCleaned.v1.json
  sample_event '["roomId", "floor"]' integer
  # A schema that is new since the base has nothing to compare with.
  passes CHECK_BASE=HEAD
  run git add "$sample"
  commit 'add the sample event'
  passes CHECK_BASE=HEAD
  sample_event '["roomId"]' none
  fails "$sample:7: [events/property-removed] the property floor at /properties/floor was removed since" CHECK_BASE=HEAD
  prints 'publish the change as a new version, RoomCleaned.v2.json, and keep this file as it was'
  sample_event '["roomId"]' integer
  fails "$sample:6: [events/required-removed] /required no longer names \"floor\"" CHECK_BASE=HEAD
  sample_event '["roomId", "floor"]' number
  fails "$sample:9: [events/keyword-changed] /properties/floor/type changed from \"integer\" to \"number\"" CHECK_BASE=HEAD
  # An added optional property and a changed description keep the promise.
  sample_event '["roomId", "floor"]' integer ',
    "wing": { "description": "The wing of the building.", "type": "string" }' 'A room was cleaned, and is ready again.'
  passes CHECK_BASE=HEAD
  # Without a base (no origin/main in the copy), nothing is compared.
  sample_event '["roomId"]' none
  passes
}

case_lint_events_breaking__deleted() {
  drop "$cancelled"
  fails "$cancelled:1: [events/schema-deleted] the schema of reservation.ReservationCancelled.v1 existed at" CHECK_BASE=HEAD
  # A renamed schema is a deleted one.
  run git checkout -- "$cancelled"
  run git mv "$cancelled" "$events_dir/ReservationCanceled.v1.json"
  fails "$cancelled:1: [events/schema-deleted]" CHECK_BASE=HEAD
  run git mv "$events_dir/ReservationCanceled.v1.json" "$cancelled"
  passes CHECK_BASE=HEAD
  # A version that no AsyncAPI document receives can go.
  sample_event '["roomId", "floor"]' integer
  run git add contracts/events/sample
  commit 'add the sample event'
  drop contracts/events/sample
  passes CHECK_BASE=HEAD
}

# The cases of the frontend add a bad file to the frontend as it is, and
# take it away again: the frontend of the repository is the good input.
case_gen_check_api_ts() {
  # Generated types that somebody edited by hand, or forgot to regenerate.
  local generated=frontend/src/lib/api/facility.gen.ts
  printf '\n// Edited by hand.\n' >> "$COPY/$generated"
  fails "$generated:1: [gen/stale]"
  run git checkout -q -- "$generated"
  passes
}

case_gen_check_api_ts__missing() {
  # A list of the operations of an API whose types were never generated.
  run cp contracts/http/facility.openapi.yaml contracts/http/sample.openapi.yaml
  run cp frontend/src/lib/api/facility.operations.yaml frontend/src/lib/api/sample.operations.yaml
  fails 'frontend/src/lib/api/sample.operations.yaml:1: [gen/missing]'
  # A list of an API without a document.
  drop contracts/http/sample.openapi.yaml
  fails 'frontend/src/lib/api/sample.operations.yaml:1: [gen/no-document]'
  drop frontend/src/lib/api/sample.operations.yaml
  # Types that no list generates any more.
  run cp frontend/src/lib/api/facility.gen.ts frontend/src/lib/api/sample.gen.ts
  fails 'frontend/src/lib/api/sample.gen.ts:1: [gen/no-document]'
  prints 'frontend/src/lib/api/sample.operations.yaml, the list of the operations'
  drop frontend/src/lib/api/sample.gen.ts
  # An API that the frontend does not call has no types.
  run cp contracts/http/facility.openapi.yaml contracts/http/sample.openapi.yaml
  passes
}

# The types of an API hold the operations that the frontend lists
# (TPL-0033): a list that changed without make gen leaves them stale.
case_gen_check_api_ts__operations() {
  local list=frontend/src/lib/api/facility.operations.yaml
  run sed -i.orig -e '/^  - registerRoom$/d' "$list"
  fails 'frontend/src/lib/api/facility.gen.ts:1: [gen/stale]'
  run git checkout -q -- "$list"
  drop "$list.orig"
  passes
}

case_lint_frontend() {
  # A feature never uses another feature.
  put frontend/src/features/sample/rooms.ts << 'EOF'
import { listRooms } from "@/features/facility/server/rooms";

export const rooms = listRooms;
EOF
  fails 'frontend/src/features/sample/rooms.ts:1: [boundaries/dependencies]'
  drop frontend/src/features/sample
  passes
}

case_lint_frontend__server_only() {
  put frontend/src/features/sample/server/rooms.ts << 'EOF'
export function loadRooms(): string[] {
  return [];
}
EOF
  fails 'frontend/src/features/sample/server/rooms.ts:1: [no-restricted-syntax]'
  put frontend/src/features/sample/server/rooms.ts << 'EOF'
import "server-only";

export function loadRooms(): string[] {
  return [];
}
EOF
  put frontend/src/app/rooms.tsx << 'EOF'
"use client";
import { loadRooms } from "@/features/sample/server/rooms";

export function Rooms() {
  return <p>{loadRooms().join(", ")}</p>;
}
EOF
  fails 'frontend/src/app/rooms.tsx:2: [no-restricted-syntax]'
  drop frontend/src/app/rooms.tsx
  passes
}

case_lint_frontend__telemetry() {
  # Only lib/telemetry/ and instrumentation.ts import a package of
  # OpenTelemetry, and only lib/telemetry/log.ts writes to the console
  # (TPL-0035).
  put frontend/src/features/sample/rooms.ts << 'EOF'
import { trace } from "@opentelemetry/api";

export const tracer = trace.getTracer("sample");
EOF
  fails 'frontend/src/features/sample/rooms.ts:1: [no-restricted-imports]'
  drop frontend/src/features/sample
  put frontend/src/features/sample/server/rooms.ts << 'EOF'
import "server-only";

export function loadRooms(): string[] {
  console.log("loading the rooms");
  return [];
}
EOF
  fails 'frontend/src/features/sample/server/rooms.ts:4: [no-console]'
  drop frontend/src/features/sample
  passes
}

case_lint_frontend_types() {
  put frontend/src/lib/format.ts << 'EOF'
export function formatCapacity(capacity: number): string {
  return capacity;
}
EOF
  fails 'frontend/src/lib/format.ts:2: [TS2322]'
  drop frontend/src/lib/format.ts
  passes
}

case_lint_frontend_types__api() {
  # A call that the API document does not allow: the types generated from
  # the document refuse it (TPL-0007, layer 1).
  put frontend/src/features/facility/server/sample.ts << 'EOF'
import "server-only";

import { facilityApi } from "@/lib/api/server/clients";

export function listByFloor() {
  return facilityApi().GET("/rooms", { params: { query: { floor: 3 } } });
}
EOF
  fails 'frontend/src/features/facility/server/sample.ts:6: [TS2353]'
  drop frontend/src/features/facility/server/sample.ts
  passes
}

# A screen calls only the operations that the frontend lists (TPL-0033):
# without registerRoom in the list, make gen writes no POST /rooms, and the
# call of the server module of Facility fails the type check.
case_lint_frontend_types__operations() {
  local list=frontend/src/lib/api/facility.operations.yaml
  local rooms=frontend/src/features/facility/server/rooms.ts call
  call=$(grep -n 'facilityApi().POST("/rooms"' "$COPY/$rooms" | cut -d : -f 1)
  [ -n "$call" ] || die "$rooms does not register a room with POST /rooms"
  run sed -i.orig -e '/^  - registerRoom$/d' "$list"
  run "$make_cmd" --no-print-directory gen-api-ts
  fails "$rooms:$call: [TS2345]"
  run git checkout -q -- "$list" frontend/src/lib/api/facility.gen.ts
  drop "$list.orig"
  passes
}

case_lint_frontend_unused() {
  put frontend/src/lib/unused.ts 'export const unused = 1;'
  fails 'frontend/src/lib/unused.ts:1: [knip/files]'
  drop frontend/src/lib/unused.ts
  passes
}

# A change is compared with its base, which a copy has only when the case
# names it.
case_lint_new_pages() {
  put frontend/src/app/sample/page.tsx 'export default function Page() { return null; }'
  fails 'frontend/src/app/sample/page.tsx:1: [e2e/new-page]' CHECK_BASE=HEAD
  # A component is not a page, and it does not stand in for a scenario.
  put frontend/src/app/sample/list.tsx 'export const list = 1;'
  put frontend/e2e/support.ts "$(cat "$COPY/frontend/e2e/support.ts") // changed"
  fails 'frontend/src/app/sample/page.tsx:1: [e2e/new-page]' CHECK_BASE=HEAD
  put frontend/e2e/sample.spec.ts '// A scenario that opens the page.'
  passes CHECK_BASE=HEAD
  # A page that the base holds is not new: a change to it needs no scenario.
  drop frontend/e2e/sample.spec.ts
  run git add frontend/src/app/sample
  commit 'add a page'
  put frontend/src/app/sample/page.tsx 'export default function Page() { return 1; }'
  passes CHECK_BASE=HEAD
}

case_test_frontend() {
  put frontend/src/lib/sample.test.ts << 'EOF'
import assert from "node:assert/strict";
import { test } from "node:test";

test("the self-test expects this test to fail", () => {
  assert.equal(1, 2);
});
EOF
  fails 'the self-test expects this test to fail'
  drop frontend/src/lib/sample.test.ts
  passes
}

# The scope of every check (tools/scripts/files.sh), through lint-shell.
bad_shell() {
  put "$1" << 'EOF'
#!/usr/bin/env bash
echo $1
EOF
}

case_scope__check_files() {
  TARGET=lint-shell
  bad_shell a.sh
  bad_shell b.sh
  fails 'a.sh' CHECK_FILES=a.sh
  omits 'b.sh'
  passes CHECK_FILES=LICENSE
  # A path is found by any way of writing it, and a directory names its files.
  fails 'a.sh' CHECK_FILES=./a.sh
  fails 'a.sh' CHECK_FILES="$COPY/a.sh"
  put scripts/c.sh << 'EOF'
#!/usr/bin/env bash
echo $1
EOF
  fails 'scripts/c.sh' CHECK_FILES=scripts
  omits 'a.sh'
  # A path that names nothing fails, and does not pass without a file.
  fails 'check/no-file' CHECK_FILES=missing.sh
}

case_scope__staged() {
  TARGET=lint-shell
  bad_shell staged.sh
  run git add staged.sh
  bad_shell untracked.sh
  fails 'staged.sh' CHECK_SCOPE=staged
  omits 'untracked.sh'
  run git reset --quiet staged.sh
  passes CHECK_SCOPE=staged
}

# The license rule: a dependency that ships under a forbidden license fails,
# and one under a weak copyleft license passes. Trivy reads the license of an
# npm package from node_modules.
npm_project_with_license() {
  put sample/package.json '{"name":"sample","version":"1.0.0","dependencies":{"somepkg":"1.0.0"}}'
  put sample/package-lock.json << 'EOF'
{
  "name": "sample",
  "version": "1.0.0",
  "lockfileVersion": 3,
  "requires": true,
  "packages": {
    "": { "name": "sample", "version": "1.0.0", "dependencies": { "somepkg": "1.0.0" } },
    "node_modules/somepkg": {
      "version": "1.0.0",
      "resolved": "https://registry.npmjs.org/somepkg/-/somepkg-1.0.0.tgz",
      "integrity": "sha512-aaaa"
    }
  }
}
EOF
  put sample/node_modules/somepkg/package.json "{\"name\":\"somepkg\",\"version\":\"1.0.0\",\"license\":\"$1\"}"
}

case_scan_deps__license() {
  npm_project_with_license GPL-3.0-only
  fails 'somepkg is under GPL-3.0-only'
  npm_project_with_license LGPL-3.0-or-later
  passes
}

# The targets that build the images and start the services would replace the
# containers of the repository itself, because every copy shares its Docker
# daemon and its Compose project. So these cases put a stand-in for the Docker
# CLI first on PATH: PostgreSQL is ready (db-server), AWS Emulator runs
# (aws-server), and every other command fails and names itself. A change outside the sources of the images skips the
# target without a call to Docker; a change to them runs the target, which
# then fails at its first call.
fake_docker() {
  mkdir -p "$COPY.bin" || die "cannot create $COPY.bin"
  cat > "$COPY.bin/docker" << 'EOF'
#!/usr/bin/env bash
case "$*" in
  *pg_isready*) exit 0 ;;
  # AWS Emulator runs already and hands out its CA, as PostgreSQL runs
  # already (tools/scripts/aws.sh server).
  "compose up "*" aws") exit 0 ;;
  "compose cp aws:"*)
    for last in "$@"; do :; done
    : > "$last"
    exit 0
    ;;
esac
echo "fake docker: $*" >&2
exit 1
EOF
  chmod +x "$COPY.bin/docker"
  printf 'PATH=%s:%s\n' "$COPY.bin" "$PATH"
}

case_smoke() {
  local path
  path=$(fake_docker)
  put docs/notes.md '# Notes'
  passes CHECK_SCOPE=changed CHECK_BASE=HEAD "$path"
  omits 'fake docker'
  put backend/notes.txt 'A change to the backend.'
  fails 'fake docker: compose config' CHECK_SCOPE=changed CHECK_BASE=HEAD "$path"
}

case_e2e() {
  local path
  path=$(fake_docker)
  put docs/notes.md '# Notes'
  passes CHECK_SCOPE=changed CHECK_BASE=HEAD "$path"
  omits 'fake docker'
  put frontend/notes.txt 'A change to the frontend.'
  fails 'fake docker: compose config' CHECK_SCOPE=changed CHECK_BASE=HEAD "$path"
}

case_scan_images() {
  local path
  path=$(fake_docker)
  put docs/notes.md '# Notes'
  passes CHECK_SCOPE=changed CHECK_BASE=HEAD "$path"
  omits 'fake docker'
  printf '# A change to the system.\n' >> "$COPY/compose.yaml"
  fails 'fake docker: compose config' CHECK_SCOPE=changed CHECK_BASE=HEAD "$path"
}

# The image of the collector is built and scanned when its sources change,
# also without a change to the images of compose.yaml.
case_scan_images__collector() {
  local path
  path=$(fake_docker)
  printf '# A change to the collector.\n' >> "$COPY/infra/collector/config.yaml"
  fails 'fake docker: build --platform linux/amd64 --tag go-nextjs-ddd-monorepo/collector:local infra/collector' CHECK_SCOPE=changed CHECK_BASE=HEAD "$path"
  prints '[collector/build]'
}

# The test of the image of the collector builds it and runs containers, which
# the stand-in for the Docker CLI refuses: a change outside its sources skips
# it, and a change to them reaches the build.
case_test_collector_image() {
  local path
  path=$(fake_docker)
  put docs/notes.md '# Notes'
  passes CHECK_SCOPE=changed CHECK_BASE=HEAD "$path"
  omits 'fake docker'
  printf '# A change to the collector.\n' >> "$COPY/infra/collector/config.yaml"
  fails 'infra/collector/config.yaml:1: [collector/build]' CHECK_SCOPE=changed CHECK_BASE=HEAD "$path"
  prints 'fake docker: build'
}

# The test of init initializes copies of HEAD and runs `make check` in each,
# which takes minutes. Without a file in scope it does nothing, and a region
# that a commit leaves without its end stops it before any check runs: init
# names the marker and changes nothing. The marker is put together here, so
# that init does not find it in this file.
case_test_init() {
  passes CHECK_SCOPE=changed CHECK_BASE=HEAD
  omits '[init/'
  put docs/notes.md "$(printf '# Notes\n\n<!-- init:remove:%s -->\n\nThe end is missing.' begin)"
  run git add docs/notes.md
  commit 'add a region without its end'
  fails 'docs/notes.md:3: [init/region]'
  prints 'after it'
  omits 'make check fails'
}

# The test of the update starts from the newest tag of a release, and a copy
# has no tags. Before the first release it proves the cases of the merge
# alone, on a small template of two versions, in seconds; after one, a clone
# without the tags fails before it copies anything.
case_test_template_update() {
  passes CHECK_SCOPE=changed CHECK_BASE=HEAD
  omits '[template-update/'
  put .github/release-please-manifest.json '{ ".": "0.0.0" }'
  run git add .github/release-please-manifest.json
  commit 'before the first release'
  passes
  omits '[template-update/'
  put .github/release-please-manifest.json '{ ".": "1.2.3" }'
  run git add .github/release-please-manifest.json
  commit 'after a release'
  fails '.github/release-please-manifest.json:1: [template-update/tags]'
  prints 'git fetch --tags'
}

# A staged change to a tool pin or to the checks puts every file in scope.
case_scope__pins() {
  TARGET=lint-shell
  bad_shell untracked.sh
  passes CHECK_SCOPE=staged
  printf '\n# A comment.\n' >> "$COPY/mise.toml"
  run git add mise.toml
  fails 'untracked.sh' CHECK_SCOPE=staged
}

case_scope__changed() {
  TARGET=lint-shell
  bad_shell old.sh
  run git add old.sh
  commit 'add a file before the base'
  run git rev-parse HEAD
  local base
  base=$(cat "$OUT")
  bad_shell committed.sh
  run git add committed.sh
  commit 'change a file after the base'
  bad_shell untracked.sh
  fails 'committed.sh' CHECK_SCOPE=changed CHECK_BASE="$base"
  prints 'untracked.sh'
  omits 'old.sh'
  drop untracked.sh
  passes CHECK_SCOPE=changed CHECK_BASE=HEAD
}

case_scope__lintignore() {
  TARGET=lint-shell
  bad_shell vendor/tool.sh
  fails 'vendor/tool.sh'
  printf 'vendor\n' >> "$COPY/.lintignore"
  passes
}

# ---------------------------------------------------------------------------
# The runner.

# case_lint_secrets__staged -> lint-secrets, and lint-secrets (staged).
target_of() {
  local name=${1#case_}
  name=${name%%__*}
  printf '%s\n' "${name//_/-}"
}

title_of() {
  local name=${1#case_} variant=
  case "$name" in
    *__*)
      variant=${name#*__}
      variant=" (${variant//_/-})"
      ;;
  esac
  printf '%s%s\n' "$(target_of "$1")" "$variant"
}

# The cases in the order of this file.
all_cases=$(grep -oE '^case_[a-z0-9_]+\(\)' "$self" | tr -d '()')

# Every check target needs a case.
missing=0
for target in "$@"; do
  found=false
  for fn in $all_cases; do
    if [ "$(target_of "$fn")" = "$target" ]; then
      found=true
      break
    fi
  done
  if [ "$found" = false ]; then
    printf '%-5s %-34s no case: add case_%s to tools/selftest/selftest.sh\n' FAIL "$target" "${target//-/_}"
    missing=$((missing + 1))
  fi
done

work_tmp=$(mktemp -d "${TMPDIR:-/tmp}/selftest.XXXXXX") || exit 2
work=$(cd "$work_tmp" && pwd -P) || exit 2
# mise gives the copies the pinned tools, as it does the repository.
export MISE_TRUSTED_CONFIG_PATHS="${MISE_TRUSTED_CONFIG_PATHS:+$MISE_TRUSTED_CONFIG_PATHS:}$work"
cleanup() {
  local running
  running=$(jobs -p)
  if [ -n "$running" ]; then
    printf '%s\n' "$running" | xargs kill 2> /dev/null
    wait
  fi
  rm -rf "$work"
}
trap cleanup EXIT

# The base copy: what Git would see in the working tree, committed.
base="$work/base"
mkdir -p "$base"
git ls-files -z --cached --others --exclude-standard \
  | while IFS= read -r -d '' file; do
    if [ -f "$file" ]; then
      printf '%s\0' "$file"
    fi
  done \
  | tar --null -T - -cf - | (cd "$base" && tar -xf -) || die "cannot copy the repository"
for dir in node_modules .venv */node_modules; do
  if [ -d "$dir" ]; then
    ln -s "$repo/$dir" "$base/$dir"
  fi
done

# From here on, the Git configuration of the user does not apply: the copies
# behave the same on every machine.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=selftest GIT_AUTHOR_EMAIL=selftest@example.invalid
export GIT_COMMITTER_NAME=selftest GIT_COMMITTER_EMAIL=selftest@example.invalid
(
  cd "$base" \
    && git init --quiet \
    && mkdir -p .git/info \
    && printf 'node_modules\n.venv\n' >> .git/info/exclude \
    && git add --all \
    && git commit --quiet --no-verify --message base
) > "$work/base.log" 2>&1 || {
  cat "$work/base.log"
  die "cannot create the base copy"
}

run_case() {
  local fn=$1 start
  start=$(date +%s)
  COPY="$work/$fn"
  OUT="$work/$fn.out"
  TARGET=$(target_of "$fn")
  LAST="the last command"
  cp -RP "$base" "$COPY" || die "cannot copy the base"
  ("$fn")
  local code=$?
  printf '%s\n' "$(($(date +%s) - start))" > "$work/$fn.time"
  return "$code"
}

passed=0
failed=0
print_result() {
  local fn=$1 code=$2 status=ok
  if [ "$code" -ne 0 ]; then
    status=FAIL
    failed=$((failed + 1))
  else
    passed=$((passed + 1))
  fi
  printf '%-5s %-34s %ss\n' "$status" "$(title_of "$fn")" "$(cat "$work/$fn.time" 2> /dev/null || echo '?')"
  if [ "$code" -ne 0 ] || [ "$verbose" = 1 ]; then
    sed 's/^/      /' "$work/$fn.log"
  fi
}

start=$(date +%s)
pids=()
names=()
for fn in $all_cases; do
  if [ -n "$only" ]; then
    case "$(title_of "$fn")" in
      *"$only"*) ;;
      *) continue ;;
    esac
  fi
  run_case "$fn" > "$work/$fn.log" 2>&1 &
  pids+=("$!")
  names+=("$fn")
  if [ "${#pids[@]}" -ge "$jobs" ]; then
    wait "${pids[0]}"
    print_result "${names[0]}" "$?"
    pids=("${pids[@]:1}")
    names=("${names[@]:1}")
  fi
done
while [ "${#pids[@]}" -gt 0 ]; do
  wait "${pids[0]}"
  print_result "${names[0]}" "$?"
  pids=("${pids[@]:1}")
  names=("${names[@]:1}")
done

summary="selftest: $passed passed, $failed failed in $(($(date +%s) - start))s"
if [ "$missing" -gt 0 ]; then
  summary="$summary; $missing check targets have no case"
fi
echo "$summary"
if [ "$failed" -gt 0 ] || [ "$missing" -gt 0 ]; then
  exit 1
fi
