package arch

import "testing"

// opener is a file of package pkg that imports pgx and runs call.
func opener(pkg, call string) string {
	return "package " + pkg + "\n\nimport (\n\t\"context\"\n\n\t\"github.com/jackc/pgx/v5\"\n)\n\n" +
		"func open(ctx context.Context, db *pgx.Conn) error {\n\t" + call + "\n\treturn nil\n}\n"
}

// The line of the call in a file of opener.
const openerLine = "10"

func TestCheckBegin(t *testing.T) {
	runCases(t, []testCase{
		{
			name:   "transaction-begin fires on pgx.BeginFunc in an adapter",
			change: put(bookingPostgres+"/outbox.go", opener("postgres", "_ = pgx.BeginFunc(ctx, db, func(pgx.Tx) error { return nil })")),
			want:   []string{bookingPostgres + "/outbox.go:" + openerLine + ": [arch/transaction-begin]"},
		},
		{
			name: "transaction-begin fires on the methods Begin, BeginTx, and BeginTxFunc, in a file that imports no driver",
			change: all(
				put(bookingPostgres+"/tx.go", opener("postgres", "_, _ = db.Begin(ctx)")),
				put(bookingPostgres+"/more.go", "package postgres\n\nimport \"context\"\n\n"+
					"func more(ctx context.Context, r *Repo) {\n\t_, _ = r.pool.BeginTx(ctx, nil)\n"+
					"\t_ = r.pool.BeginTxFunc(ctx, nil, nil)\n}\n"),
			),
			want: []string{
				bookingPostgres + "/more.go:6: [arch/transaction-begin]",
				bookingPostgres + "/more.go:7: [arch/transaction-begin]",
				bookingPostgres + "/tx.go:" + openerLine + ": [arch/transaction-begin]",
			},
		},
		{
			name: "transaction-begin fires on SQL that begins a transaction, in a command and in another platform package",
			change: all(
				put("backend/cmd/catalog/migrate.go", opener("main", "_, _ = db.Exec(ctx, \"begin isolation level serializable\")")),
				put(platformClock+"/sql.go", "package clock\n\nimport \"database/sql\"\n\n"+
					"func start(db *sql.DB) {\n\t_, _ = db.Exec(`\n\t\tSTART TRANSACTION`)\n}\n"),
			),
			want: []string{
				"backend/cmd/catalog/migrate.go:" + openerLine + ": [arch/transaction-begin]",
				platformClock + "/sql.go:6: [arch/transaction-begin]",
			},
		},
		{
			name: "transaction-begin passes platform/postgres and the packages under it",
			change: all(
				put("backend/internal/platform/postgres/tx.go", opener("postgres", "_, _ = db.Begin(ctx)")),
				put("backend/internal/platform/postgres/postgrestest/tx.go", opener("postgrestest", "_, _ = db.BeginTx(ctx, pgx.TxOptions{})")),
			),
		},
		{
			name: "transaction-begin passes a test, which plays another transaction",
			change: all(
				put(bookingPostgres+"/conn.go", opener("postgres", "_ = db.Ping(ctx)")),
				put(bookingPostgres+"/lock_integration_test.go", "//go:build integration\n\n"+
					opener("postgres_test", "_, _ = db.Begin(ctx)")),
			),
		},
		{
			name: "transaction-begin passes a method named Begin in a package without a driver, and other SQL",
			change: all(
				put(bookingApp+"/span.go", "package app\n\ntype span struct{}\n\nfunc (span) Begin() int { return 0 }\n\n"+
					"var _ = span{}.Begin()\n"),
				put(bookingPostgres+"/conn.go", opener("postgres", "_, _ = db.Exec(ctx, \"SELECT 'BEGIN'\")")),
			),
		},
	})
}
