package arch

import (
	"go/ast"
	"go/token"
	"path"
	"strconv"
)

// The rules on transactions, and the one on the data of events, need the types
// of some expressions: that s.rooms is a field whose type is the port
// RoomDirectory, for instance. The rules
// read the code without compiling it, so this file types only what the
// declarations of the module say outright: a name that a function declares
// with a type or with a value of a known type, a field of a struct of the
// module, and a variable of a package. Anything else, such as the result of a
// call, has no type here, and the rules say nothing about it.

// typeName names a type declared at the top level of a package. dir is the
// directory of a package of the module, relative to the root of the
// repository, or the import path of a package outside the module.
type typeName struct {
	dir, name string
}

// written is a node of the module, with the package and the file in which it
// is written: the imports of the file resolve the names in the node.
type written[N ast.Node] struct {
	pkg  *goPackage
	file *goFile
	node N
}

// declarations indexes what the non-test files of the module declare at the
// top level of their packages.
type declarations struct {
	module   *module
	packages map[string]*goPackage
	types    map[typeName]written[*ast.TypeSpec]
	// vars holds the declared type of each variable of a package.
	vars  map[typeName]written[ast.Expr]
	funcs map[typeName]written[*ast.FuncDecl]
	// methods holds the methods of each type, by their names.
	methods map[typeName]map[string]written[*ast.FuncDecl]
}

// maxDepth bounds how deep the typing follows values, fields, and embedded
// types: deep enough for the code of a use case, and a guard against a
// declaration that refers to itself.
const maxDepth = 8

// newDeclarations indexes the declarations of the module.
func newDeclarations(m *module) *declarations {
	d := &declarations{
		module:   m,
		packages: map[string]*goPackage{},
		types:    map[typeName]written[*ast.TypeSpec]{},
		vars:     map[typeName]written[ast.Expr]{},
		funcs:    map[typeName]written[*ast.FuncDecl]{},
		methods:  map[typeName]map[string]written[*ast.FuncDecl]{},
	}
	for _, p := range m.packages {
		d.packages[p.dir] = p
	}
	for _, p := range m.packages {
		for _, f := range p.files {
			if f.test {
				continue
			}
			for _, decl := range f.syntax.Decls {
				switch decl := decl.(type) {
				case *ast.GenDecl:
					d.addGenDecl(p, f, decl)
				case *ast.FuncDecl:
					d.addFuncDecl(p, f, decl)
				}
			}
		}
	}
	return d
}

func (d *declarations) addGenDecl(p *goPackage, f *goFile, decl *ast.GenDecl) {
	for _, spec := range decl.Specs {
		switch spec := spec.(type) {
		case *ast.TypeSpec:
			d.types[typeName{p.dir, spec.Name.Name}] = written[*ast.TypeSpec]{p, f, spec}
		case *ast.ValueSpec:
			if decl.Tok != token.VAR || spec.Type == nil {
				continue
			}
			for _, name := range spec.Names {
				d.vars[typeName{p.dir, name.Name}] = written[ast.Expr]{p, f, spec.Type}
			}
		}
	}
}

func (d *declarations) addFuncDecl(p *goPackage, f *goFile, decl *ast.FuncDecl) {
	w := written[*ast.FuncDecl]{p, f, decl}
	if decl.Recv == nil || len(decl.Recv.List) == 0 {
		d.funcs[typeName{p.dir, decl.Name.Name}] = w
		return
	}
	recv, ok := d.resolve(p, f, decl.Recv.List[0].Type)
	if !ok {
		return
	}
	if d.methods[recv] == nil {
		d.methods[recv] = map[string]written[*ast.FuncDecl]{}
	}
	d.methods[recv][decl.Name.Name] = w
}

// resolve returns the name of the type that expr, a type written in the file
// f of the package p, refers to, without pointers and type arguments.
func (d *declarations) resolve(p *goPackage, f *goFile, expr ast.Expr) (typeName, bool) {
	for {
		switch e := expr.(type) {
		case *ast.StarExpr:
			expr = e.X
		case *ast.ParenExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		case *ast.Ident:
			return typeName{p.dir, e.Name}, true
		case *ast.SelectorExpr:
			x, ok := e.X.(*ast.Ident)
			if !ok {
				return typeName{}, false
			}
			dir, ok := d.imported(f, x.Name)
			return typeName{dir, e.Sel.Name}, ok
		default:
			return typeName{}, false
		}
	}
}

// imported returns the directory, or the import path outside the module, of
// the package that the file f imports under name.
func (d *declarations) imported(f *goFile, name string) (string, bool) {
	for _, spec := range f.syntax.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		dir := importPath
		local := path.Base(importPath)
		if rel, ok := d.module.relative(importPath); ok {
			dir = path.Join(backendDir, rel)
			if p := d.packages[dir]; p != nil && p.name != "" {
				local = p.name
			}
		}
		if spec.Name != nil {
			local = spec.Name.Name
		}
		if local == name {
			return dir, true
		}
	}
	return "", false
}

// field returns the type of the field name of the struct t, which may be a
// field of an embedded struct.
func (d *declarations) field(t typeName, name string, depth int) (typeName, bool) {
	decl, ok := d.types[t]
	if !ok || depth > maxDepth {
		return typeName{}, false
	}
	st, ok := decl.node.Type.(*ast.StructType)
	if !ok {
		return typeName{}, false
	}
	var embedded []ast.Expr
	for _, f := range st.Fields.List {
		if len(f.Names) == 0 {
			if embeddedName(f.Type) == name {
				return d.resolve(decl.pkg, decl.file, f.Type)
			}
			embedded = append(embedded, f.Type)
			continue
		}
		for _, n := range f.Names {
			if n.Name == name {
				return d.resolve(decl.pkg, decl.file, f.Type)
			}
		}
	}
	for _, e := range embedded {
		inner, ok := d.resolve(decl.pkg, decl.file, e)
		if !ok {
			continue
		}
		if ft, ok := d.field(inner, name, depth+1); ok {
			return ft, true
		}
	}
	return typeName{}, false
}

// embeddedName returns the name of the field that an embedded type gives a
// struct.
func embeddedName(expr ast.Expr) string {
	for {
		switch e := expr.(type) {
		case *ast.StarExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		case *ast.Ident:
			return e.Name
		case *ast.SelectorExpr:
			return e.Sel.Name
		default:
			return ""
		}
	}
}

// isStruct reports whether t is a struct type of the module.
func (d *declarations) isStruct(t typeName) bool {
	decl, ok := d.types[t]
	if !ok {
		return false
	}
	_, ok = decl.node.Type.(*ast.StructType)
	return ok
}

// isInterface reports whether t is an interface type of the module.
func (d *declarations) isInterface(t typeName) bool {
	decl, ok := d.types[t]
	if !ok {
		return false
	}
	_, ok = decl.node.Type.(*ast.InterfaceType)
	return ok
}

// members returns the types that a value of the type t holds: the types of
// the fields of a struct, and the interfaces that an interface embeds.
func (d *declarations) members(t typeName) []typeName {
	decl, ok := d.types[t]
	if !ok {
		return nil
	}
	var fields []*ast.Field
	switch typ := decl.node.Type.(type) {
	case *ast.StructType:
		fields = typ.Fields.List
	case *ast.InterfaceType:
		for _, f := range typ.Methods.List {
			if len(f.Names) == 0 {
				fields = append(fields, f)
			}
		}
	}
	var members []typeName
	for _, f := range fields {
		if m, ok := d.resolve(decl.pkg, decl.file, f.Type); ok {
			members = append(members, m)
		}
	}
	return members
}

// binding is one declaration of a name in a function: with a type, with a
// value whose type the name takes, or, when both are nil, in a way that
// gives the name no known type, such as a range clause.
type binding struct {
	typ   ast.Expr
	value ast.Expr
}

// scope types the expressions of one function and of the function literals
// inside it. It knows the names that the function declares anywhere in its
// body, whatever the block: a name that it declares twice with types that
// differ has no type, so that an inner name never takes the type of an outer
// one.
type scope struct {
	d     *declarations
	pkg   *goPackage
	file  *goFile
	names map[string][]binding
}

// newScope returns the scope of fn, a declaration of the file f of the
// package p, or a function literal in it.
func newScope(d *declarations, p *goPackage, f *goFile, fn ast.Node) *scope {
	s := &scope{d: d, pkg: p, file: f, names: map[string][]binding{}}
	if decl, ok := fn.(*ast.FuncDecl); ok {
		s.declareFields(decl.Recv)
		s.declareFields(decl.Type.Params)
		s.declareFields(decl.Type.Results)
	}
	ast.Inspect(fn, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			s.declareFields(n.Type.Params)
			s.declareFields(n.Type.Results)
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE {
				s.declareValues(n.Lhs, n.Rhs)
			}
		case *ast.ValueSpec:
			if n.Type != nil {
				for _, name := range n.Names {
					s.declare(name, binding{typ: n.Type})
				}
				break
			}
			names := make([]ast.Expr, len(n.Names))
			for i, name := range n.Names {
				names[i] = name
			}
			s.declareValues(names, n.Values)
		case *ast.RangeStmt:
			if n.Tok == token.DEFINE {
				s.declareValues([]ast.Expr{n.Key, n.Value}, nil)
			}
		}
		return true
	})
	return s
}

func (s *scope) declareFields(fields *ast.FieldList) {
	if fields == nil {
		return
	}
	for _, f := range fields.List {
		for _, name := range f.Names {
			s.declare(name, binding{typ: f.Type})
		}
	}
}

// declareValues declares the names on the left of a := or of a var with the
// values on the right; with more names than values, as for the results of a
// call, the names get no known type.
func (s *scope) declareValues(names, values []ast.Expr) {
	for i, e := range names {
		name, ok := e.(*ast.Ident)
		if !ok {
			continue
		}
		var b binding
		if len(names) == len(values) {
			b.value = values[i]
		}
		s.declare(name, b)
	}
}

func (s *scope) declare(name *ast.Ident, b binding) {
	if name.Name != "_" {
		s.names[name.Name] = append(s.names[name.Name], b)
	}
}

// declares reports whether the function declares name.
func (s *scope) declares(name string) bool {
	_, ok := s.names[name]
	return ok
}

// typeOf returns the type of the value of expr, when the declarations tell it.
func (s *scope) typeOf(expr ast.Expr) (typeName, bool) {
	return s.typeAt(expr, 0)
}

func (s *scope) typeAt(expr ast.Expr, depth int) (typeName, bool) {
	if depth > maxDepth {
		return typeName{}, false
	}
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return s.typeAt(e.X, depth+1)
	case *ast.StarExpr:
		return s.typeAt(e.X, depth+1)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return s.typeAt(e.X, depth+1)
		}
	case *ast.CompositeLit:
		if e.Type != nil {
			return s.d.resolve(s.pkg, s.file, e.Type)
		}
	case *ast.Ident:
		return s.nameType(e.Name, depth)
	case *ast.SelectorExpr:
		return s.selectorType(e, depth)
	}
	return typeName{}, false
}

// nameType returns the type of a name that the function declares, or of a
// variable of its package.
func (s *scope) nameType(name string, depth int) (typeName, bool) {
	bindings, ok := s.names[name]
	if !ok {
		v, ok := s.d.vars[typeName{s.pkg.dir, name}]
		if !ok {
			return typeName{}, false
		}
		return s.d.resolve(v.pkg, v.file, v.node)
	}
	var t typeName
	for i, b := range bindings {
		var bt typeName
		ok := false
		switch {
		case b.typ != nil:
			bt, ok = s.d.resolve(s.pkg, s.file, b.typ)
		case b.value != nil:
			bt, ok = s.typeAt(b.value, depth+1)
		}
		if !ok || (i > 0 && bt != t) {
			return typeName{}, false
		}
		t = bt
	}
	return t, true
}

// selectorType returns the type of a variable of another package, or of a
// field.
func (s *scope) selectorType(e *ast.SelectorExpr, depth int) (typeName, bool) {
	if x, ok := e.X.(*ast.Ident); ok && !s.declares(x.Name) {
		if dir, ok := s.d.imported(s.file, x.Name); ok {
			v, ok := s.d.vars[typeName{dir, e.Sel.Name}]
			if !ok {
				return typeName{}, false
			}
			return s.d.resolve(v.pkg, v.file, v.node)
		}
	}
	t, ok := s.typeAt(e.X, depth+1)
	if !ok {
		return typeName{}, false
	}
	return s.d.field(t, e.Sel.Name, depth+1)
}
