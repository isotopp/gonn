package docsource

import (
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"regexp"
	"slices"
	"strings"
)

// Reply is the first line of an NNTP reply.
type Reply struct {
	Code, Text string
	Places     []string
}

var (
	verb       = regexp.MustCompile(`%[^a-zA-Z%]*[a-zA-Z]`)
	writes     = regexp.MustCompile(`^(Write|Print|Fprint)`)
	replyStart = regexp.MustCompile(`^(%[0-9]*d |[1-5][0-9][0-9][ \r])`)
)

const howToReply = "send a reply with a function that has the parameters code and text"

// Replies returns the replies of the packages of s, sorted by code and text. The
// rule is:
//
//   - A function with the parameters code and text, side by side, makes or sends a
//     reply. It is called, and never a value.
//   - Its callers give it a constant code, and a text of constants, + and
//     fmt.Sprintf, whose other parts read as Unknown. Only such a function passes on
//     its own code and text.
//   - Only the functions trusted use the fields code and text of a struct, or a
//     connection for more than its methods other than Write. Their names are written
//     as "send" or "(*session).send".
//   - No constant that is written begins as a reply does, except in them.
func (s *Source) Replies(trusted ...string) ([]Reply, error) {
	s.problems = nil
	std, err := s.imports.Import("net")
	if err != nil {
		return nil, err
	}
	r := replyReader{Source: s, trusted: map[string]bool{}, found: map[[2]string][]string{}}
	r.conn = std.Scope().Lookup("Conn").Type().Underlying().(*types.Interface)
	for _, name := range trusted {
		r.trusted[name] = false
	}
	for _, f := range s.files {
		r.Info = f.info
		for _, decl := range f.syntax.Decls {
			r.in = nil
			if function, ok := decl.(*ast.FuncDecl); ok {
				r.in = f.info.Defs[function.Name].(*types.Func)
			}
			ast.PreorderStack(decl, nil, r.look)
		}
	}
	for name, is := range r.trusted {
		if !is {
			s.problems = append(s.problems, fmt.Errorf("the test trusts %s, and there is no such function", name))
		}
	}
	var replies []Reply
	for key, places := range r.found {
		replies = append(replies, Reply{key[0], key[1], union(places)})
	}
	slices.SortFunc(replies, func(a, b Reply) int { return strings.Compare(a.Code+a.Text, b.Code+b.Text) })
	return replies, errors.Join(s.problems...)
}

type replyReader struct {
	*Source
	*types.Info
	trusted map[string]bool // Whether there is one of the name.
	conn    *types.Interface
	in      *types.Func // Nil outside of functions.
	found   map[[2]string][]string
}

func (r *replyReader) look(node ast.Node, stack []ast.Node) bool {
	if name, ok := node.(*ast.Ident); ok {
		if use, ok := r.Uses[name].(*types.Func); ok && codeAt(use) >= 0 {
			r.reply(name, codeAt(use), stack)
		}
	}
	if r.in != nil {
		name := strings.ReplaceAll(r.in.FullName(), r.in.Pkg().Path()+".", "")
		if _, ok := r.trusted[name]; ok {
			r.trusted[name] = true
			return true
		}
	}
	switch node := node.(type) {
	case *ast.Ident:
		if use, ok := r.Uses[node].(*types.Var); ok && use.IsField() && (use.Name() == "code" || use.Name() == "text") {
			r.fail(node, "the %s of a reply by itself: "+howToReply, use.Name())
		}
	case *ast.CompositeLit:
		if made, ok := r.TypeOf(node).Underlying().(*types.Struct); ok && len(node.Elts) > 0 && made.Field(0).Name() == "code" {
			r.fail(node, "a reply written out: "+howToReply)
		}
	case *ast.CallExpr:
		if made := called(r.Info, node); made == nil || !writes.MatchString(made.Name()) {
			break
		}
		for _, arg := range node.Args {
			if made, ok := arg.(*ast.CallExpr); ok && len(made.Args) == 1 {
				arg = made.Args[0] // []byte("...")
			}
			if line, _ := text(r.Info, arg); replyStart.MatchString(line) {
				r.fail(node, "%q begins as a reply does: "+howToReply, line)
			}
		}
	}
	if expr, ok := node.(ast.Expr); ok && r.Types[expr].IsValue() && types.Implements(r.TypeOf(expr), r.conn) {
		if method, ok := stack[len(stack)-1].(*ast.SelectorExpr); !ok || method.Sel.Name == "Write" || method.Sel.Name == "ReadFrom" {
			r.fail(expr, "a connection used here: "+howToReply+", and write the lines after it with one that the test trusts")
		}
	}
	return true
}

// reply looks at one use of a function whose parameter number at is the code.
func (r *replyReader) reply(name *ast.Ident, at int, stack []ast.Node) {
	call, _ := callOf(name, stack)
	if call == nil {
		r.fail(name, "%s as a value: call it where the reply is known", name.Name)
		return
	}
	code, words := call.Args[at], call.Args[at+1]
	if own := codeAt(r.in); own >= 0 && r.isParam(code, own) && r.isParam(words, own+1) {
		return
	}
	if r.Types[code].Value == nil {
		r.fail(call, "the code of the reply is no constant: write a call for each code")
		return
	}
	key := [2]string{r.Types[code].Value.String(), r.text(words)}
	r.found[key] = append(r.found[key], r.place(call))
}

// codeAt returns the place of the parameter code of a function that makes or sends
// a reply, or -1.
func codeAt(function *types.Func) int {
	if function == nil {
		return -1
	}
	params := function.Signature().Params()
	for i := range params.Len() - 1 {
		if params.At(i).Name() == "code" && params.At(i+1).Name() == "text" {
			return i
		}
	}
	return -1
}

// isParam reports whether expr is parameter number i of this function.
func (r *replyReader) isParam(expr ast.Expr, i int) bool {
	name, ok := expr.(*ast.Ident)
	return ok && r.Uses[name] == r.in.Signature().Params().At(i)
}

func (r *replyReader) text(expr ast.Expr) string {
	if known, ok := text(r.Info, expr); ok {
		return known
	}
	switch expr := expr.(type) {
	case *ast.BinaryExpr:
		return r.text(expr.X) + r.text(expr.Y)
	case *ast.CallExpr:
		if function := called(r.Info, expr); function != nil && function.FullName() == "fmt.Sprintf" {
			if format, ok := text(r.Info, expr.Args[0]); ok {
				return verb.ReplaceAllString(format, Unknown)
			}
		}
	}
	return Unknown
}
