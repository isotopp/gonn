// Package docsource reads the log messages and the NNTP replies of gonn from
// its Go source, so that tests can check the reference docs against them. Only
// tests use it.
//
// It type-checks the packages that the gonn command is built from, and finds
// out which texts an expression can have: constants, sums of texts, variables
// with all that is assigned to them, parameters with what the callers pass, and
// functions with all that they return. A part that is known only at run time
// reads as Unknown. A call that it cannot follow is an error and never left out.
package docsource

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Unknown stands for the part of a text that is known only at run time.
const Unknown = "…"

// Source is the type-checked source of some packages.
type Source struct {
	fset  *token.FileSet
	root  string
	files []file

	// functions has each function with a body: declared ones under
	// types.Func.FullName, since each package sees its own object for one of
	// another package, and a literal under the variable that holds it.
	functions map[any]*function
	params    map[types.Object]param
	calls     map[any][]call
	// asValue has the functions that are used other than by a call, so that not
	// all their callers are known.
	asValue map[any]bool
	// byInterface has the names of the methods that are called through an
	// interface, which can lead to any type.
	byInterface map[string]bool
	assigned    map[types.Object][]assignment
}

type file struct {
	syntax *ast.File
	info   *types.Info
	pkg    *types.Package
}

type function struct {
	info    *types.Info
	body    *ast.BlockStmt
	params  []types.Object
	results []types.Object // Only those with a name.
	// variadic is set if the last parameter takes the rest of the arguments.
	variadic bool
}

type param struct {
	function any
	index    int
}

type call struct {
	info *types.Info
	expr *ast.CallExpr
}

// assignment is a value that a variable gets: expr, or its result number index
// if expr is a call with several results. A nil expr is a value that this
// package does not follow.
type assignment struct {
	info  *types.Info
	expr  ast.Expr
	index int
	stmt  ast.Node
}

type listedPackage struct {
	ImportPath, Dir, Export string
	GoFiles, IgnoredGoFiles []string
	Module                  *struct {
		Main bool
		Dir  string
	}
}

// Load reads the packages of this module that patterns name, and with deps
// also those that they need. The second result names the files that the build
// tags leave out, which are not read.
func Load(deps bool, patterns ...string) (*Source, []string, error) {
	// With -export the go command compiles what is not in its cache.
	list := exec.Command("go", append([]string{"list", "-mod=vendor", "-export", "-deps",
		"-json=ImportPath,Dir,Export,GoFiles,IgnoredGoFiles,Module"}, patterns...)...)
	var stderr bytes.Buffer
	list.Stderr = &stderr
	out, err := list.Output()
	if err != nil {
		return nil, nil, fmt.Errorf("go list: %w\n%s", err, stderr.String())
	}
	var own []listedPackage
	exports := map[string]string{}
	for decoder := json.NewDecoder(bytes.NewReader(out)); ; {
		var p listedPackage
		if err := decoder.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, nil, fmt.Errorf("decode the output of go list: %w", err)
		}
		exports[p.ImportPath] = p.Export
		if p.Module != nil && p.Module.Main {
			own = append(own, p)
		}
	}
	if len(own) == 0 {
		return nil, nil, errors.New("go list found no package of this module")
	}
	if !deps {
		own = own[len(own)-len(patterns):] // -deps lists a package after what it needs.
	}

	s := &Source{
		fset: token.NewFileSet(), root: own[0].Module.Dir,
		functions: map[any]*function{}, params: map[types.Object]param{}, calls: map[any][]call{},
		asValue: map[any]bool{}, byInterface: map[string]bool{}, assigned: map[types.Object][]assignment{},
	}
	compiled := importer.ForCompiler(s.fset, "gc", func(path string) (io.ReadCloser, error) {
		if exports[path] == "" {
			return nil, fmt.Errorf("go list gives no export data for %s", path)
		}
		return os.Open(exports[path])
	})
	var leftOut []string
	for _, p := range own {
		for _, name := range p.IgnoredGoFiles {
			if !strings.HasSuffix(name, "_test.go") {
				leftOut = append(leftOut, filepath.Join(p.Dir, name))
			}
		}
		info := &types.Info{
			Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
			Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
		}
		var syntax []*ast.File
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(s.fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				return nil, nil, err
			}
			syntax = append(syntax, f)
		}
		pkg, err := (&types.Config{Importer: compiled}).Check(p.ImportPath, s.fset, syntax, info)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range syntax {
			s.files = append(s.files, file{f, info, pkg})
		}
	}
	for _, f := range s.files {
		s.index(f)
	}
	return s, leftOut, nil
}

// position is where a node is, relative to the module.
func (s *Source) position(node ast.Node) string {
	at := s.fset.Position(node.Pos())
	if name, err := filepath.Rel(s.root, at.Filename); err == nil {
		at.Filename = name
	}
	return fmt.Sprintf("%s:%d", at.Filename, at.Line)
}

// index notes the functions, calls and assignments of a file.
func (s *Source) index(f file) {
	called := map[*ast.Ident]bool{}
	literal := map[*ast.FuncLit]types.Object{}
	ast.Inspect(f.syntax, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.FuncDecl:
			if node.Body != nil {
				s.function(f.info, functionKey(f.info.Defs[node.Name]), node.Type, node.Body)
			}
		case *ast.CallExpr:
			if name := calledName(node); name != nil {
				called[name] = true
				if key := functionKey(f.info.Uses[name]); key != nil {
					s.calls[key] = append(s.calls[key], call{f.info, node})
				}
				if method, ok := f.info.Uses[name].(*types.Func); ok {
					if receiver := method.Signature().Recv(); receiver != nil && types.IsInterface(receiver.Type()) {
						s.byInterface[method.Name()] = true
					}
				}
			}
		case *ast.AssignStmt:
			for i, left := range node.Lhs {
				object := objectOf(f.info, left)
				if object == nil {
					continue
				}
				value := assignment{info: f.info, stmt: node}
				if node.Tok == token.ASSIGN || node.Tok == token.DEFINE {
					value.expr, value.index = node.Rhs[0], i
					if len(node.Rhs) == len(node.Lhs) {
						value.expr, value.index = node.Rhs[i], 0
					}
				}
				s.assigned[object] = append(s.assigned[object], value)
				if function, ok := value.expr.(*ast.FuncLit); ok {
					literal[function] = object
				}
			}
		case *ast.ValueSpec:
			for i, name := range node.Names {
				if len(node.Values) == 0 {
					continue // The zero value is no text.
				}
				value := assignment{f.info, node.Values[0], i, node}
				if len(node.Values) == len(node.Names) {
					value.expr, value.index = node.Values[i], 0
				}
				s.assigned[f.info.Defs[name]] = append(s.assigned[f.info.Defs[name]], value)
			}
		case *ast.RangeStmt:
			for _, left := range []ast.Expr{node.Key, node.Value} {
				if object := objectOf(f.info, left); object != nil {
					s.assigned[object] = append(s.assigned[object], assignment{info: f.info, stmt: node})
				}
			}
		case *ast.UnaryExpr:
			if object := objectOf(f.info, node.X); node.Op == token.AND && object != nil {
				s.assigned[object] = append(s.assigned[object], assignment{info: f.info, stmt: node})
			}
		case *ast.FuncLit:
			var key any = node
			if object := literal[node]; object != nil {
				key = object
			}
			s.function(f.info, key, node.Type, node.Body)
		case *ast.Ident:
			if key := functionKey(f.info.Uses[node]); key != nil && !called[node] {
				s.asValue[key] = true
			}
		}
		return true
	})
}

func (s *Source) function(info *types.Info, key any, signature *ast.FuncType, body *ast.BlockStmt) {
	fn := &function{info: info, body: body}
	for _, field := range signature.Params.List {
		_, fn.variadic = field.Type.(*ast.Ellipsis)
		if len(field.Names) == 0 {
			fn.params = append(fn.params, nil)
		}
		for _, name := range field.Names {
			object := info.Defs[name]
			if object != nil {
				s.params[object] = param{key, len(fn.params)}
			}
			fn.params = append(fn.params, object)
		}
	}
	if signature.Results != nil {
		for _, field := range signature.Results.List {
			for _, name := range field.Names {
				fn.results = append(fn.results, info.Defs[name])
			}
		}
	}
	s.functions[key] = fn
}

// functionKey is what Source.functions has a function under: nil if object is
// none, and the variable if it is one that holds a function.
func functionKey(object types.Object) any {
	switch object := object.(type) {
	case *types.Func:
		return object.Origin().FullName()
	case *types.Var:
		if _, ok := object.Type().Underlying().(*types.Signature); ok && !object.IsField() {
			return object
		}
	}
	return nil
}

// calledName is the name of the function that a call names, or nil.
func calledName(call *ast.CallExpr) *ast.Ident {
	switch function := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return function
	case *ast.SelectorExpr:
		return function.Sel
	}
	return nil
}

// otherCallers reports whether a function can have callers that calls lacks.
func (s *Source) otherCallers(key any) bool {
	name, _ := key.(string)
	method := strings.HasPrefix(name, "(")
	return s.asValue[key] || method && s.byInterface[name[strings.LastIndex(name, ".")+1:]]
}

func callee(c call) any {
	if name := calledName(c.expr); name != nil {
		return functionKey(c.info.Uses[name])
	}
	return nil
}

// objectOf is the variable that an expression names, or nil.
func objectOf(info *types.Info, expr ast.Expr) types.Object {
	name, ok := expr.(*ast.Ident)
	if !ok || name.Name == "_" {
		return nil
	}
	if object := info.Defs[name]; object != nil {
		return object
	}
	if object, ok := info.Uses[name].(*types.Var); ok {
		return object
	}
	return nil
}

// unique sorts texts and drops repeated ones.
func unique(texts []string) []string {
	slices.Sort(texts)
	return slices.Compact(texts)
}
