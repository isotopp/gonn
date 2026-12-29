// Package docsource reads the log messages and the NNTP replies of gonn from
// its Go source, so that tests can check the reference docs against them. Only
// tests use it.
//
// It does not work out what an expression can be. It has a rule for how gonn
// writes a log call and a reply, and all else is an error with its place: see
// [Source.Messages] and [Source.Replies]. A test lists the few places that cannot
// keep the rule. It does not see
//
//   - whether these lists are right, only that they name what is there;
//   - what other modules and Go itself log, also through a logger that gonn hands
//     them, and what is printed without a logger;
//   - the lines that follow a reply, unless one is a constant that begins as a reply
//     does, and what else the listed functions write to a connection;
//   - what reflect and unsafe do, and the files that Load names.
package docsource

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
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
	fset     *token.FileSet
	root     string
	files    []file
	imports  types.Importer
	declared map[string]function // By types.Func.FullName.
	problems []error
}

type file struct {
	syntax *ast.File
	info   *types.Info
}

type function struct {
	info *types.Info
	body *ast.BlockStmt
}

// Load reads a package of this module, and with deps also those that it needs.
// The second result names the files that the build tags leave out, which are not
// read.
func Load(deps bool, path string) (*Source, []string, error) {
	// With -export the go command compiles what is not in its cache.
	list := exec.Command("go", "list", "-mod=vendor", "-export", "-deps", "-json=ImportPath,Dir,Export,GoFiles,IgnoredGoFiles,Module", path)
	list.Stderr = new(bytes.Buffer)
	out, err := list.Output()
	if err != nil {
		return nil, nil, fmt.Errorf("go list: %w\n%s", err, list.Stderr)
	}
	exports := map[string]string{}
	s := &Source{fset: token.NewFileSet(), declared: map[string]function{}}
	s.imports = importer.ForCompiler(s.fset, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) })
	var leftOut []string
	// A package comes after what it needs.
	for decoder := json.NewDecoder(bytes.NewReader(out)); decoder.More(); {
		var p struct {
			ImportPath, Dir, Export string
			GoFiles, IgnoredGoFiles []string
			Module                  struct {
				Main bool
				Dir  string
			}
		}
		if err := decoder.Decode(&p); err != nil {
			return nil, nil, fmt.Errorf("decode the output of go list: %w", err)
		}
		exports[p.ImportPath] = p.Export
		if !p.Module.Main || !deps && p.ImportPath != path {
			continue
		}
		s.root = p.Module.Dir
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
			s.files = append(s.files, file{f, info})
		}
		if _, err := (&types.Config{Importer: s.imports}).Check(p.ImportPath, s.fset, syntax, info); err != nil {
			return nil, nil, err
		}
		for _, f := range syntax {
			for _, decl := range f.Decls {
				if decl, ok := decl.(*ast.FuncDecl); ok && decl.Body != nil {
					s.declared[info.Defs[decl.Name].(*types.Func).FullName()] = function{info, decl.Body}
				}
			}
		}
	}
	return s, leftOut, nil
}

// place is where a node is, relative to the module.
func (s *Source) place(node ast.Node) string {
	at := s.fset.Position(node.Pos())
	return fmt.Sprintf("%s:%d", strings.TrimPrefix(at.Filename, s.root+"/"), at.Line)
}

func (s *Source) fail(node ast.Node, format string, args ...any) {
	s.problems = append(s.problems, fmt.Errorf("%s: %s", s.place(node), fmt.Sprintf(format, args...)))
}

// text returns the text of a constant.
func text(info *types.Info, expr ast.Expr) (string, bool) {
	value := info.Types[expr].Value
	if value == nil || value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(value), true
}

// called returns the function or method that a call names, or nil.
func called(info *types.Info, call *ast.CallExpr) *types.Func {
	name, _ := call.Fun.(*ast.Ident)
	if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
		name = selector.Sel
	}
	function, _ := info.Uses[name].(*types.Func)
	return function
}

// callOf returns the call that is made of a function by its name, where stack has
// the nodes around the name, and the node around the call. The call is nil if the
// function is used as a value.
func callOf(name *ast.Ident, stack []ast.Node) (call *ast.CallExpr, around ast.Node) {
	var used ast.Node = name
	if selector, ok := stack[len(stack)-1].(*ast.SelectorExpr); ok {
		used, stack = selector, stack[:len(stack)-1]
	}
	if call, ok := stack[len(stack)-1].(*ast.CallExpr); ok && call.Fun == used {
		return call, stack[len(stack)-2]
	}
	return nil, nil
}

func union(lists ...[]string) []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(lists...))))
}
