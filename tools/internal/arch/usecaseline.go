package arch

import (
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"slices"
	"strconv"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// The rule use-case-line (TPL-0035): every use case that changes something
// writes the line of who did what, and the package usecase of platform writes
// it, around the use case, where module.go of the context hands the use case
// to its adapters. So module.go hands every use case of app, a use case as
// the rule actor-input defines it, to one of the functions of that package:
// Change or ChangeWithoutResult, which write the line, with the name of the
// use case, the name of its method or function; or Read, which writes none,
// for a use case that changes nothing. The use case is the argument itself,
// a method value or a function of app, such as rooms.RegisterRoom, so that
// the rule sees it. Which of them changes something, the rule does not see;
// review does.
//
// A use case that the adapters call around module.go would write no line:
// no other code of the context calls a use case of app, tests aside. The rule
// sees a call, or a method value, on a value whose type the declarations tell
// is a type of app (types.go); in the package of module.go, where the use
// cases come from the constructors of app and have no type here, it sees any
// selector of the name of a use case that is no argument of the package
// usecase. A use case reached through another package, such as a helper of
// platform, is not seen.

// useCasePackage is the package that writes the line of a use case.
var useCasePackage = path.Join(contextsDir, platformName, "usecase")

// The functions of useCasePackage that take a use case: wrapNamed with its
// name, as the argument before it, and wrapRead without.
var (
	wrapNamed = []string{"Change", "ChangeWithoutResult"}
	wrapRead  = "Read"
)

// useCaseDecl is a use case of the package app of a context.
type useCaseDecl struct {
	// name is the name of the method or of the function, which its line
	// writes.
	name string
	// recv is the type of the receiver of a method, and the zero value for a
	// function.
	recv typeName
	file *goFile
	pos  token.Pos
}

// checkUseCaseLines applies the rule use-case-line to each context.
func (c *checker) checkUseCaseLines(d *declarations) {
	for _, context := range c.contexts {
		useCases := c.useCasesOf(d, context)
		if len(useCases) == 0 {
			continue
		}
		wired, arguments := c.wiredUseCases(d, context)
		for _, u := range useCases {
			if !wired[u.name] {
				c.add(finding.Finding{
					Path: u.file.path, Line: c.module.line(u.pos), Rule: RuleUseCaseLine, See: seeTelemetry,
					Message: "the use case " + u.name + " has no line of who did what: module.go of " + context +
						" does not hand it to usecase.Change, usecase.ChangeWithoutResult, or usecase.Read",
					Fix: "in module.go, hand the adapter usecase.Change(logger, \"" + u.name + "\", <the value of app>." + u.name +
						", <what it changed>) for a use case that changes something, usecase.ChangeWithoutResult for one that " +
						"returns an error alone, or usecase.Read(<the value of app>." + u.name + ") for one that only reads",
				})
			}
		}
		c.checkUseCaseCalls(d, context, useCases, arguments)
	}
}

// useCasesOf returns the use cases of the package app of the context.
func (c *checker) useCasesOf(d *declarations, context string) []useCaseDecl {
	var list []useCaseDecl
	for _, p := range c.module.packages {
		if p.dir != layerDir(context, layerApp) {
			continue
		}
		for _, f := range p.files {
			if f.test {
				continue
			}
			for _, decl := range f.syntax.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || !takesContextFirst(d, p, f, fn) {
					continue
				}
				if _, ok := useCaseName(fn); !ok {
					continue
				}
				u := useCaseDecl{name: fn.Name.Name, file: f, pos: fn.Name.Pos()}
				if fn.Recv != nil && len(fn.Recv.List) > 0 {
					u.recv, _ = d.resolve(p, f, fn.Recv.List[0].Type)
				}
				list = append(list, u)
			}
		}
	}
	return list
}

// takesContextFirst reports whether the first parameter of fn is a
// context.Context.
func takesContextFirst(d *declarations, p *goPackage, f *goFile, fn *ast.FuncDecl) bool {
	params := paramTypes(fn.Type.Params)
	if len(params) == 0 {
		return false
	}
	first, ok := d.resolve(p, f, params[0])
	return ok && first == contextType
}

// wiredUseCases reads the calls of the package usecase in the package of
// module.go of the context, tests aside. It returns the names of the use
// cases that they take, and the selectors that they take as a use case. A
// name that differs from the use case is a finding.
func (c *checker) wiredUseCases(d *declarations, context string) (map[string]bool, map[*ast.SelectorExpr]bool) {
	wired := map[string]bool{}
	arguments := map[*ast.SelectorExpr]bool{}
	for _, p := range c.module.packages {
		if p.loc.area != areaContext || p.loc.context != context || p.loc.layer != layerRoot {
			continue
		}
		for _, f := range p.files {
			if f.test {
				continue
			}
			ast.Inspect(f.syntax, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				wrap, ok := c.useCaseWrap(d, f, call)
				if !ok {
					return true
				}
				at := 0
				if slices.Contains(wrapNamed, wrap) {
					at = 2
				}
				if len(call.Args) <= at {
					return true
				}
				run, ok := call.Args[at].(*ast.SelectorExpr)
				if !ok {
					c.addUseCaseWrap(f, call.Args[at], "usecase."+wrap+" takes "+types.ExprString(call.Args[at])+
						", which names no use case of app")
					return true
				}
				arguments[run] = true
				wired[run.Sel.Name] = true
				if at == 0 {
					return true
				}
				if name, ok := stringLiteral(call.Args[1]); !ok || name != run.Sel.Name {
					c.addUseCaseWrap(f, call.Args[1], "usecase."+wrap+" names the use case "+run.Sel.Name+" "+
						types.ExprString(call.Args[1])+" in its line")
				}
				return true
			})
		}
	}
	return wired, arguments
}

// useCaseWrap returns the name of the function of the package usecase that
// call calls, if it calls Change, ChangeWithoutResult, or Read.
func (c *checker) useCaseWrap(d *declarations, f *goFile, call *ast.CallExpr) (string, bool) {
	fun := call.Fun
	if index, ok := fun.(*ast.IndexExpr); ok {
		fun = index.X
	}
	if index, ok := fun.(*ast.IndexListExpr); ok {
		fun = index.X
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	if dir, ok := d.imported(f, x.Name); !ok || dir != useCasePackage {
		return "", false
	}
	if name := sel.Sel.Name; name == wrapRead || slices.Contains(wrapNamed, name) {
		return name, true
	}
	return "", false
}

// stringLiteral returns the value of a literal string.
func stringLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

func (c *checker) addUseCaseWrap(f *goFile, at ast.Expr, message string) {
	c.add(finding.Finding{
		Path: f.path, Line: c.module.line(at.Pos()), Rule: RuleUseCaseLine, See: seeTelemetry,
		Message: message + "; the line names each use case by the name of its method or function",
		Fix: "hand usecase.Change and usecase.ChangeWithoutResult the name of the use case, as a literal string, and " +
			"the use case itself, a method value or a function of app, such as usecase.Change(logger, \"BookRoom\", " +
			"reservations.BookRoom, ...)",
	})
}

// checkUseCaseCalls reports each use of a use case of the context, outside
// app and the domain, that is no argument of the package usecase.
func (c *checker) checkUseCaseCalls(d *declarations, context string, useCases []useCaseDecl, arguments map[*ast.SelectorExpr]bool) {
	byName := map[string][]useCaseDecl{}
	for _, u := range useCases {
		byName[u.name] = append(byName[u.name], u)
	}
	appDir := layerDir(context, layerApp)
	for _, p := range c.module.packages {
		if p.loc.area != areaContext || p.loc.context != context || p.loc.layer == layerApp || p.loc.layer == layerDomain {
			continue
		}
		for _, f := range p.files {
			if f.test {
				continue
			}
			for _, decl := range f.syntax.Decls {
				s := newScope(d, p, f, decl)
				ast.Inspect(decl, func(n ast.Node) bool {
					sel, ok := n.(*ast.SelectorExpr)
					if !ok || arguments[sel] || len(byName[sel.Sel.Name]) == 0 {
						return true
					}
					if !c.reachesUseCase(s, f, sel, byName[sel.Sel.Name], appDir, p.loc.layer == layerRoot) {
						return true
					}
					c.add(finding.Finding{
						Path: f.path, Line: c.module.line(sel.Pos()), Rule: RuleUseCaseLine, See: seeTelemetry,
						Message: types.ExprString(sel) + " reaches the use case " + sel.Sel.Name + " of app around module.go, " +
							"so that it writes no line of who did what",
						Fix: "let module.go hand the use case to the adapter through usecase.Change, usecase.ChangeWithoutResult, " +
							"or usecase.Read, as a field of the struct of use cases that the adapter takes, and call that field",
					})
					return true
				})
			}
		}
	}
}

// reachesUseCase reports whether sel may be one of the use cases: a function
// of app named through its package, or a method of a type of app on a value
// of that type. In the package of module.go, a value whose type the
// declarations do not tell counts too.
func (c *checker) reachesUseCase(s *scope, f *goFile, sel *ast.SelectorExpr, candidates []useCaseDecl, appDir string, root bool) bool {
	if x, ok := sel.X.(*ast.Ident); ok && !s.declares(x.Name) {
		if dir, ok := s.d.imported(f, x.Name); ok {
			return dir == appDir && slices.ContainsFunc(candidates, func(u useCaseDecl) bool { return u.recv == typeName{} })
		}
	}
	t, ok := s.typeOf(sel.X)
	if !ok {
		return root
	}
	return slices.ContainsFunc(candidates, func(u useCaseDecl) bool { return u.recv != typeName{} && u.recv == t })
}
