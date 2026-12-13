package arch

import (
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// txOwner is the one package that begins and ends transactions (TPL-0032),
// with the packages under it.
var txOwner = path.Join(contextsDir, platformName, "postgres")

// beginMethods are the names of the functions and methods of the drivers of
// the database that open a transaction: those of pgx (on a pool, a
// connection, or a transaction, which opens a nested one) and of
// database/sql.
var beginMethods = map[string]bool{"Begin": true, "BeginTx": true, "BeginFunc": true, "BeginTxFunc": true}

// statementMethods are the names of the methods that run SQL, which opens a
// transaction when the statement is BEGIN or START TRANSACTION.
var statementMethods = map[string]bool{
	"Exec": true, "ExecContext": true, "Query": true, "QueryContext": true, "QueryRow": true, "QueryRowContext": true,
}

// beginStatement matches the SQL that opens a transaction.
var beginStatement = regexp.MustCompile(`(?i)^\s*(BEGIN|START\s+TRANSACTION)\b`)

// checkBegin applies the rule transaction-begin: no code outside
// platform/postgres opens a transaction. It reads the packages that import a
// driver of the database, which alone can open one, and leaves the tests
// out: a test plays another transaction, such as a relay that holds a lock,
// to prove what the code under test does then.
func (c *checker) checkBegin() {
	for _, p := range c.module.packages {
		if p.dir == txOwner || strings.HasPrefix(p.dir, txOwner+"/") || !importsDriver(p) {
			continue
		}
		for _, f := range p.files {
			if !f.test {
				c.checkBeginFile(f)
			}
		}
	}
}

// importsDriver reports whether a file of the package, other than a test,
// imports pgx or database/sql.
func importsDriver(p *goPackage) bool {
	for _, f := range p.files {
		if f.test {
			continue
		}
		for _, spec := range f.syntax.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}
			for _, driver := range []string{"database/sql", "github.com/jackc/pgx"} {
				if importPath == driver || strings.HasPrefix(importPath, driver+"/") {
					return true
				}
			}
		}
	}
	return false
}

// checkBeginFile reports each call in f that opens a transaction.
func (c *checker) checkBeginFile(f *goFile) {
	ast.Inspect(f.syntax, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		how := ""
		switch {
		case beginMethods[sel.Sel.Name]:
			how = types.ExprString(sel)
		case statementMethods[sel.Sel.Name]:
			for _, arg := range call.Args {
				if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if sql, err := strconv.Unquote(lit.Value); err == nil && beginStatement.MatchString(sql) {
						how = types.ExprString(sel) + " and " + strings.TrimSpace(sql)
					}
				}
			}
		}
		if how == "" {
			return true
		}
		c.add(finding.Finding{
			Path: f.path, Line: c.module.line(call.Pos()), Rule: RuleTransactionBegin, See: seeTransactions,
			Message: "this file opens a transaction with " + how + ", outside " + txOwner,
			Fix: "hand the work to Run or ReadStale of the port of the transactions of the context, which " +
				"adapter/postgres implements with platform/postgres; a form of transaction that platform/postgres " +
				"lacks belongs there, as ActOnFact does, so that one package begins and ends every transaction; " +
				"if the call opens no transaction, give the method another name",
		})
		return true
	})
}
