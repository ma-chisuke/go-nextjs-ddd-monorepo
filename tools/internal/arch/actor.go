package arch

import (
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"strconv"
	"strings"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// The rules on the actor of a use case (TPL-0030): who runs a use case comes
// to it as the field Actor of its input, which the adapter that calls the use
// case builds, and never from a context.Context.
//
// A use case is what the package app of a context offers its adapters: an
// exported function of the package (backend/internal/<context>/internal/app,
// test files aside), or an exported method of an exported type of it, whose
// first parameter is a context.Context. A function of app that takes no
// context does no I/O, and is no use case, such as a parser of a value.
//
// A package of the domain or of app (any package under internal/domain/ or
// internal/app/ of a context, test files aside) reads a value of a context
// when it imports platform/apitoken, the package that carries the caller of a
// request in a context, or when it uses the method Value of a
// context.Context; a call of a method Value with one argument on a value whose
// type the declarations do not tell counts too (types.go). The rule takes
// every value of a context for the actor: the domain and app pass a context
// on for its deadline and its cancellation, and read nothing from it. A
// function of another package that reads a context for them, or a port whose
// adapter does, is not seen; review holds that.

// actorField is the field of the input of every use case that holds the
// actor, and actorType the name of its type, which the domain of each context
// declares (app in a context without a domain layer).
const (
	actorField = "Actor"
	actorType  = "Actor"
)

// contextType is the type of a context of the standard library.
var contextType = typeName{"context", "Context"}

// callerPackage carries the verified caller of a request in its context.
var callerPackage = path.Join(contextsDir, platformName, "apitoken")

// checkActors applies the rules actor-input and actor-context.
func (c *checker) checkActors(d *declarations) {
	for _, p := range c.module.packages {
		if p.loc.area != areaContext || (p.loc.layer != layerApp && p.loc.layer != layerDomain) {
			continue
		}
		useCases := p.dir == layerDir(p.loc.context, layerApp)
		for _, f := range p.files {
			if f.test {
				continue
			}
			for _, decl := range f.syntax.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if ok && useCases {
					c.checkActorInput(d, p, f, fn)
				}
				c.checkContextValues(newScope(d, p, f, decl), f, decl, p.loc.layer)
			}
		}
	}
}

// checkActorInput reports a use case whose input has no actor.
func (c *checker) checkActorInput(d *declarations, p *goPackage, f *goFile, fn *ast.FuncDecl) {
	name, ok := useCaseName(fn)
	if !ok {
		return
	}
	params := paramTypes(fn.Type.Params)
	if len(params) == 0 {
		return
	}
	if first, ok := d.resolve(p, f, params[0]); !ok || first != contextType {
		return
	}
	switch len(params) {
	case 1:
		c.addActorInput(f, fn, name+" takes nothing after its context")
		return
	case 2:
	default:
		c.addActorInput(f, fn, name+" takes "+strconv.Itoa(len(params)-1)+" parameters after its context, not one input")
		return
	}
	input := params[1]
	what := name + " takes " + types.ExprString(input) + " after its context"
	t, ok := d.resolve(p, f, input)
	if !ok || !d.isStruct(t) {
		c.addActorInput(f, fn, what+", which is no struct of the module")
		return
	}
	field, ok := d.field(t, actorField, 0)
	if !ok {
		c.addActorInput(f, fn, what+", which has no field "+actorField)
		return
	}
	if field.name != actorType {
		c.addActorInput(f, fn, what+", whose field "+actorField+" has the type "+field.name+", not "+actorType)
	}
}

// useCaseName returns the name of a use case, such as Rooms.RegisterRoom, and
// whether fn is exported, and a method of an exported type when it is a
// method. Whether it takes a context, the caller checks.
func useCaseName(fn *ast.FuncDecl) (string, bool) {
	if !fn.Name.IsExported() {
		return "", false
	}
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name, true
	}
	recv := embeddedName(fn.Recv.List[0].Type)
	if !token.IsExported(recv) {
		return "", false
	}
	return recv + "." + fn.Name.Name, true
}

// paramTypes returns the type of each parameter of a function, once for each
// name of a field such as `a, b int`.
func paramTypes(params *ast.FieldList) []ast.Expr {
	var list []ast.Expr
	for _, p := range params.List {
		for range max(len(p.Names), 1) {
			list = append(list, p.Type)
		}
	}
	return list
}

func (c *checker) addActorInput(f *goFile, fn *ast.FuncDecl, message string) {
	c.add(finding.Finding{
		Path: f.path, Line: c.module.line(fn.Name.Pos()), Rule: RuleActorInput, See: seeActors,
		Message: "the use case " + message + "; a use case is an exported function of app, or an exported method " +
			"of an exported type of app, whose first parameter is a context.Context",
		Fix: "give the use case one input after its context, a struct whose field " + actorField + " has the type " +
			actorType + " of the domain of the context (of app in a context without a domain layer): the operation " +
			"of adapter/http builds it from apitoken.CallerFrom, a consumer of events or scheduled work as the " +
			"process of the context; a function that is no use case takes no context, or is not exported",
	})
}

// judgeActorImport applies the rule actor-context to an import of a non-test
// file, and reports whether it fired.
func (c *checker) judgeActorImport(e importEdge) bool {
	layer := e.pkg.loc.layer
	if e.file.test || e.pkg.loc.area != areaContext || (layer != layerApp && layer != layerDomain) {
		return false
	}
	if !e.inside || (e.dir != callerPackage && !strings.HasPrefix(e.dir, callerPackage+"/")) {
		return false
	}
	c.addActorContext(e.file.path, e.line, layer, "imports "+e.dir+", which carries the caller of a request in a context")
	return true
}

// checkContextValues reports each read of a value of a context in decl: the
// method Value of a context.Context, or of a type that embeds one, used or
// called. A call of a method Value
// with one argument, as Context.Value takes, on a value whose type the
// declarations do not tell, such as the result of a call, counts as a read
// too.
func (c *checker) checkContextValues(s *scope, f *goFile, decl ast.Decl, layer string) {
	// The number of arguments of each selector that a call calls.
	arguments := map[*ast.SelectorExpr]int{}
	ast.Inspect(decl, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				arguments[sel] = len(call.Args)
			}
		}
		return true
	})
	ast.Inspect(decl, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != contextValue {
			return true
		}
		if t, ok := s.typeOf(sel.X); ok {
			if !s.d.isContext(t, 0) {
				return true
			}
		} else if n, called := arguments[sel]; !called || n != 1 || c.isPackageName(s, f, sel.X) {
			return true
		}
		c.addActorContext(f.path, c.module.line(sel.Pos()), layer,
			"reads "+types.ExprString(sel)+", a value of a context.Context")
		return true
	})
}

// contextValue is the method of a context.Context that reads a value of it.
const contextValue = "Value"

// isContext reports whether t is a context.Context, or a struct or an
// interface of the module that embeds one and has its method Value.
func (d *declarations) isContext(t typeName, depth int) bool {
	if t == contextType {
		return true
	}
	decl, ok := d.types[t]
	if !ok || depth > maxDepth {
		return false
	}
	if _, own := d.methods[t][contextValue]; own {
		return false
	}
	var fields []*ast.Field
	switch typ := decl.node.Type.(type) {
	case *ast.StructType:
		fields = typ.Fields.List
	case *ast.InterfaceType:
		fields = typ.Methods.List
	}
	for _, field := range fields {
		if len(field.Names) > 0 {
			continue
		}
		if inner, ok := d.resolve(decl.pkg, decl.file, field.Type); ok && d.isContext(inner, depth+1) {
			return true
		}
	}
	return false
}

// isPackageName reports whether expr is the name of a package that the file
// imports, and no name that the function declares.
func (c *checker) isPackageName(s *scope, f *goFile, expr ast.Expr) bool {
	x, ok := expr.(*ast.Ident)
	if !ok || s.declares(x.Name) {
		return false
	}
	_, imported := s.d.imported(f, x.Name)
	return imported
}

func (c *checker) addActorContext(file string, line int, layer, message string) {
	c.add(finding.Finding{
		Path: file, Line: line, Rule: RuleActorContext, See: seeActors,
		Message: "the " + layer + " layer " + message + "; the domain and app read neither the actor nor any other " +
			"value from a context",
		Fix: "take the actor as the field " + actorField + " of the input of the use case, which the adapter that " +
			"calls it builds: the operation of adapter/http from apitoken.CallerFrom, a consumer of events or " +
			"scheduled work as the process of the context; pass anything else that the use case needs in its input " +
			"as well",
	})
}
