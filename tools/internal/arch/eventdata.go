package arch

import (
	"go/ast"
	"go/types"
	"path"
	"slices"
	"strconv"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

// envelope is the type of the envelope of an integration event. Its field
// envelopeData holds the data, in the words of the context that published it.
var envelope = typeName{path.Join(contextsDir, platformName, "event"), "Envelope"}

const envelopeData = "Data"

// checkEventData applies the rule event-data: app passes an envelope on, and
// does not read its data, which the handler in adapter/event/ translates into
// the words of the context (TPL-0031). It reads the packages of app that
// import the envelope, tests aside. A field Data whose type the declarations
// do not tell, such as that of the variable of a range clause, counts as the
// data of an envelope there.
func (c *checker) checkEventData(d *declarations) {
	for _, p := range c.module.packages {
		if p.loc.area != areaContext || p.loc.layer != layerApp || !c.importsEnvelope(p) {
			continue
		}
		for _, f := range p.files {
			if f.test {
				continue
			}
			for _, decl := range f.syntax.Decls {
				c.checkEventDataIn(newScope(d, p, f, decl), f, decl)
			}
		}
	}
}

// importsEnvelope reports whether a file of the package, other than a test,
// imports the package of the envelope.
func (c *checker) importsEnvelope(p *goPackage) bool {
	return slices.ContainsFunc(p.files, func(f *goFile) bool {
		return !f.test && slices.ContainsFunc(f.syntax.Imports, func(spec *ast.ImportSpec) bool {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return false
			}
			rel, ok := c.module.relative(importPath)
			return ok && path.Join(backendDir, rel) == envelope.dir
		})
	})
}

// checkEventDataIn reports each use of the data of an envelope in decl.
func (c *checker) checkEventDataIn(s *scope, f *goFile, decl ast.Decl) {
	ast.Inspect(decl, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != envelopeData {
			return true
		}
		if t, ok := s.typeOf(sel.X); ok && t != envelope {
			return true
		}
		// A name of another package, such as a type Data, is no field.
		if x, ok := sel.X.(*ast.Ident); ok && !s.declares(x.Name) {
			if _, ok := s.d.imported(f, x.Name); ok {
				return true
			}
		}
		c.add(finding.Finding{
			Path: f.path, Line: c.module.line(sel.Pos()), Rule: RuleEventData, See: seeEvents,
			Message: "app reads " + types.ExprString(sel) + ", the data of an integration event",
			Fix: "read the data in adapter/event/, the one place of a context that knows the shape of an event: " +
				"the handler of a consumer translates it into an input of the use case in the words of the context, " +
				"and the mapping of a publisher writes it",
		})
		return true
	})
}
