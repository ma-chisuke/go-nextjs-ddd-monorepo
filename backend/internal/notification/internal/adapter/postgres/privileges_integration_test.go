//go:build integration

package postgres_test

import (
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
)

// The runtime role works with the rows of its own schema, and with nothing
// else (TPL-0005, TPL-0009).
func TestRuntimeRolePrivileges(t *testing.T) {
	t.Parallel()
	pool := postgrestest.Open(t, "notification")
	denied := map[string]string{
		"create a table in its schema":        "CREATE TABLE notification.intruder (id integer)",
		"change a table":                      "ALTER TABLE notifications ADD COLUMN intruder integer",
		"drop a table":                        "DROP TABLE notifications",
		"empty a table":                       "TRUNCATE notifications",
		"read the schema of Reservation":      "SELECT 1 FROM reservation.reservations",
		"read the schema of Facility":         "SELECT 1 FROM facility.rooms",
		"create a table in the public schema": "CREATE TABLE public.intruder (id integer)",
	}
	for what, statement := range denied {
		if _, err := pool.Exec(t.Context(), statement); err == nil {
			t.Errorf("the runtime role of Notification could %s", what)
		}
	}
}
