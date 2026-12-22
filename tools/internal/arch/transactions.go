package arch

import (
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"slices"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// A use case runs its database work as a function that it hands to the port
// of its transactions (TPL-0032): an interface of app with a method Run,
// HandleFact, RunJob, or ReadStale that takes a function. HandleFact is Run
// for the fact of an event, which the inbox of the context records first
// (TPL-0031), and RunJob is HandleFact for the invocation of a job, which
// also takes the lock of the job (TPL-0036).
// The function receives the stores of its
// transaction, or the generated queries in a context without a domain layer
// (TPL-0003). It runs again after each conflict, and its transaction stays
// open while it runs, so it touches the database alone, through what it
// receives, and starts no second transaction.
//
// The rules find such a function by its shape: a function literal of the
// context that takes what the function of such a method takes, or a
// function or method of the module with that parameter that a call gets as an
// argument, such as tx.Run(ctx, s.book). They see what the function itself
// uses, not what a helper that it calls uses.

// txMethods are the names of the methods of a port of transactions.
var txMethods = []string{"Run", "HandleFact", "RunJob", "ReadStale"}

// txShape is what the rules know of the transactions of one context.
type txShape struct {
	// ports are the ports of the transactions: the interfaces of app with a
	// method of txMethods that takes a function.
	ports map[typeName]bool
	// stores are the types that those functions receive.
	stores map[typeName]bool
	// reach holds the stores and each type that a function reaches through
	// them: the types of their fields, and the interfaces that they embed.
	// The function may use those.
	reach map[typeName]bool
}

// findTxShape returns the transactions of a context, which has none when its
// app declares no port of transactions.
func findTxShape(m *module, d *declarations, context string) txShape {
	shape := txShape{ports: map[typeName]bool{}, stores: map[typeName]bool{}, reach: map[typeName]bool{}}
	for _, p := range m.packages {
		if p.loc.area != areaContext || p.loc.context != context || p.loc.layer != layerApp {
			continue
		}
		for _, f := range p.files {
			if !f.test {
				shape.addPorts(d, p, f)
			}
		}
	}
	var queue []typeName
	for t := range shape.stores {
		queue = append(queue, t)
	}
	for len(queue) > 0 {
		t := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if !shape.reach[t] {
			shape.reach[t] = true
			queue = append(queue, d.members(t)...)
		}
	}
	return shape
}

// addPorts adds the ports of transactions that the file f of p declares,
// with the types that their functions receive.
func (shape txShape) addPorts(d *declarations, p *goPackage, f *goFile) {
	for _, decl := range f.syntax.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			spec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			iface, ok := spec.Type.(*ast.InterfaceType)
			if !ok {
				continue
			}
			for _, method := range iface.Methods.List {
				for _, t := range functionArguments(d, p, f, method) {
					shape.ports[typeName{p.dir, spec.Name.Name}] = true
					shape.stores[t] = true
				}
			}
		}
	}
}

// functionArguments returns, for a method of txMethods of an interface,
// the types of the parameters of the functions that it takes.
func functionArguments(d *declarations, p *goPackage, f *goFile, method *ast.Field) []typeName {
	sig, ok := method.Type.(*ast.FuncType)
	if !ok || !slices.ContainsFunc(method.Names, func(n *ast.Ident) bool { return slices.Contains(txMethods, n.Name) }) {
		return nil
	}
	var stores []typeName
	for _, param := range sig.Params.List {
		fn, ok := param.Type.(*ast.FuncType)
		if !ok {
			continue
		}
		for _, arg := range fn.Params.List {
			if t, ok := d.resolve(p, f, arg.Type); ok {
				stores = append(stores, t)
			}
		}
	}
	return stores
}

// txCheck applies the rules transaction-port and transaction-nested to the
// functions of the transactions of one context.
type txCheck struct {
	*checker
	d     *declarations
	shape txShape
	// checked holds the declared functions that were checked, which a use
	// case may hand to more than one transaction.
	checked map[*ast.FuncDecl]bool
	// reported holds the expressions that have a finding: a function
	// literal inside a declared function is checked as part of it, and as a
	// function of its own.
	reported map[token.Pos]bool
}

// checkTransactions applies the rules on transactions: transaction-port and
// transaction-nested to each context that has a port of transactions.
func (c *checker) checkTransactions(d *declarations) {
	for _, context := range c.contexts {
		shape := findTxShape(c.module, d, context)
		if len(shape.ports) == 0 {
			continue
		}
		t := &txCheck{checker: c, d: d, shape: shape, checked: map[*ast.FuncDecl]bool{}, reported: map[token.Pos]bool{}}
		for _, p := range c.module.packages {
			if p.loc.area != areaContext || p.loc.context != context {
				continue
			}
			for _, f := range p.files {
				if f.test {
					continue
				}
				for _, decl := range f.syntax.Decls {
					t.findFunctions(p, f, decl)
				}
			}
		}
	}
}

// findFunctions checks each function of a transaction in decl: a function
// literal that takes the stores, and a declared function that takes them and
// that a call gets as an argument. A function inside another one is checked
// as part of it.
func (t *txCheck) findFunctions(p *goPackage, f *goFile, decl ast.Decl) {
	s := newScope(t.d, p, f, decl)
	where := describeDecl(decl)
	ast.Inspect(decl, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			if t.takesStores(p, f, n.Type) {
				t.inspect(s, "a function that "+where+" runs in a transaction", n.Body)
				return false
			}
		case *ast.CallExpr:
			for _, arg := range n.Args {
				t.checkHandedOn(s, arg)
			}
		}
		return true
	})
}

// describeDecl names the function that a declaration declares, as
// "Reservations.BookRoom", or the variables that it declares.
func describeDecl(decl ast.Decl) string {
	switch decl := decl.(type) {
	case *ast.FuncDecl:
		if decl.Recv != nil && len(decl.Recv.List) > 0 {
			if recv := embeddedName(decl.Recv.List[0].Type); recv != "" {
				return recv + "." + decl.Name.Name
			}
		}
		return decl.Name.Name
	case *ast.GenDecl:
		for _, spec := range decl.Specs {
			if v, ok := spec.(*ast.ValueSpec); ok && len(v.Names) > 0 {
				return "the variable " + v.Names[0].Name
			}
		}
	}
	return "the declaration"
}

// takesStores reports whether a function of the signature sig, written in
// the file f of p, receives the stores of a transaction.
func (t *txCheck) takesStores(p *goPackage, f *goFile, sig *ast.FuncType) bool {
	for _, param := range sig.Params.List {
		if typ, ok := t.d.resolve(p, f, param.Type); ok && t.shape.stores[typ] {
			return true
		}
	}
	return false
}

// checkHandedOn checks a declared function that takes the stores and that a
// call gets as the argument arg, such as tx.Run(ctx, s.book).
func (t *txCheck) checkHandedOn(s *scope, arg ast.Expr) {
	fn, ok := t.declaredFunc(s, arg)
	if !ok || fn.node.Body == nil || t.checked[fn.node] || !t.takesStores(fn.pkg, fn.file, fn.node.Type) {
		return
	}
	t.checked[fn.node] = true
	inner := newScope(t.d, fn.pkg, fn.file, fn.node)
	t.inspect(inner, describeDecl(fn.node)+", a function that runs in a transaction,", fn.node.Body)
}

// declaredFunc returns the function or the method that expr names, when expr
// names one rather than a variable.
func (t *txCheck) declaredFunc(s *scope, expr ast.Expr) (written[*ast.FuncDecl], bool) {
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident:
		if !s.declares(e.Name) {
			fn, ok := t.d.funcs[typeName{s.pkg.dir, e.Name}]
			return fn, ok
		}
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && !s.declares(x.Name) {
			if dir, ok := t.d.imported(s.file, x.Name); ok {
				fn, ok := t.d.funcs[typeName{dir, e.Sel.Name}]
				return fn, ok
			}
		}
		if recv, ok := s.typeOf(e.X); ok {
			fn, ok := t.d.methods[recv][e.Sel.Name]
			return fn, ok
		}
	}
	return written[*ast.FuncDecl]{}, false
}

// inspect reports each value in n, the body of a function of a transaction
// or a part of it, whose type is a port other than the stores. what
// describes the function, as the subject of a message. It leaves out the
// names that are no values: those that a statement declares, the field names
// of composite literals, and labels.
func (t *txCheck) inspect(s *scope, what string, n ast.Node) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncType, *ast.BranchStmt:
			return false
		case *ast.LabeledStmt:
			t.inspect(s, what, n.Stmt)
			return false
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				return true
			}
			for _, e := range n.Rhs {
				t.inspect(s, what, e)
			}
			return false
		case *ast.ValueSpec:
			for _, e := range n.Values {
				t.inspect(s, what, e)
			}
			return false
		case *ast.KeyValueExpr:
			if _, ok := n.Key.(*ast.Ident); ok {
				t.inspect(s, what, n.Value)
				return false
			}
		case *ast.SelectorExpr:
			// The name after the dot is a field or a method, not a value
			// of its own.
			if !t.report(s, what, n) {
				t.inspect(s, what, n.X)
			}
			return false
		case *ast.Ident:
			t.report(s, what, n)
		}
		return true
	})
}

// report reports expr when its type is a port of the transactions, or a
// port that the function does not receive. A port is an interface of the
// module outside the domain layer. It reports whether expr was a port.
func (t *txCheck) report(s *scope, what string, expr ast.Expr) bool {
	typ, ok := s.typeOf(expr)
	if !ok {
		return false
	}
	nested := t.shape.ports[typ]
	if !nested && (t.shape.reach[typ] || !t.d.isInterface(typ) || t.d.types[typ].pkg.loc.layer == layerDomain) {
		return false
	}
	if t.reported[expr.Pos()] {
		return true
	}
	t.reported[expr.Pos()] = true
	port := typ.name
	if typ.dir != s.pkg.dir {
		port = path.Base(typ.dir) + "." + typ.name
	}
	value := types.ExprString(expr)
	f := finding.Finding{Path: s.file.path, Line: t.module.line(expr.Pos()), See: seeTransactions}
	if nested {
		f.Rule = RuleTransactionNested
		f.Message = what + " uses " + value + ", whose type " + port + " is the port of the transactions, " +
			"and so starts a second transaction"
		f.Fix = "do the work of the transaction inside its function, through the stores that it receives; " +
			"a use case that needs two transactions runs them one after the other, not one inside the other"
	} else {
		f.Rule = RuleTransactionPort
		f.Message = what + " uses " + value + ", whose type " + port + " is a port and not one of the stores " +
			"of the transaction"
		f.Fix = "the function runs again after each conflict and holds its transaction open while it runs, so it " +
			"touches the database alone: call the port before Run, HandleFact, RunJob, or ReadStale, hand the answer to the function, " +
			"and read again inside the function, through its stores, what the decision rests on"
	}
	t.add(f)
	return true
}
