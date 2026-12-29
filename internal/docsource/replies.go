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

// replyFormat is how a reply is written: its code, a blank and its text.
var replyFormat = regexp.MustCompile(`^(%03d|[1-5][0-9][0-9]) (.*?)(\r\n|$)`)

// Replies returns the replies that the packages of s write with fmt.Fprintf,
// sorted by code and text. The code and the text are the arguments of the
// function that writes, or two fields of a struct.
func (s *Source) Replies() ([]Reply, error) {
	var problems []error
	found := map[[2]string][]string{} // The places by code and text.
	for _, f := range s.files {
		ast.Inspect(f.syntax, func(node ast.Node) bool {
			made, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if pkg, name := calledPackage(f.info, made); pkg != "fmt" || name != "Fprintf" {
				return true
			}
			formats := s.finder().texts(f.info, made.Args[1], nil)
			format := replyFormat.FindStringSubmatch(formats[0])
			if len(formats) != 1 || format == nil {
				return true
			}
			place := s.position(made)
			add := func(place, code, text string) {
				// A function that may refuse returns no text if it does not.
				if key := [2]string{code, text}; text != "" {
					found[key] = append(found[key], place)
				}
			}
			switch code, text := format[1], format[2]; {
			case code == "%03d" && text == "%s":
				s.finder().pairs(f.info, made.Args[2], made.Args[3], add)
			case code != "%03d" && text == "%s":
				find := s.finder()
				for _, at := range find.contexts(f.info, made.Args[2:3], nil) {
					for _, text := range find.texts(f.info, made.Args[2], at) {
						add(place, code, text)
					}
				}
			case code != "%03d":
				add(place, code, verb.ReplaceAllString(text, Unknown))
			default:
				problems = append(problems, fmt.Errorf("%s: docsource cannot follow this reply", place))
			}
			return true
		})
	}
	var replies []Reply
	for key, places := range found {
		if key[0] == Unknown {
			problems = append(problems, fmt.Errorf("%s: the code of the reply %q is not known", places[0], key[1]))
			continue
		}
		replies = append(replies, Reply{key[0], key[1], unique(places)})
	}
	slices.SortFunc(replies, func(a, b Reply) int { return strings.Compare(a.Code+a.Text, b.Code+b.Text) })
	return replies, errors.Join(problems...)
}

// pairs calls add with each code and text that belong together, and with the
// place where they are given.
func (f *finder) pairs(info *types.Info, code, text ast.Expr, add func(place, code, text string)) {
	if value, ok := structOf(info, code, text); ok {
		f.fieldPairs(value, code.(*ast.SelectorExpr).Sel.Name, text.(*ast.SelectorExpr).Sel.Name, add)
		return
	}
	for _, at := range f.contexts(info, []ast.Expr{code, text}, nil) {
		code, text := given(info, code, at), given(info, text, at)
		together := false
		for _, one := range f.assigned[objectOf(code.info, code.expr)] {
			for _, other := range f.assigned[objectOf(text.info, text.expr)] {
				if one.stmt == other.stmt { // code, text = 423, "..."
					together = true
					f.product(one, other, nil, add)
				}
			}
		}
		if !together {
			f.product(code.assignment, text.assignment, func(value assignment) bound {
				if value == code.assignment {
					return code.at
				}
				return text.at
			}, add)
		}
	}
}

// product calls add with each code together with each text.
func (f *finder) product(code, text assignment, at func(assignment) bound, add func(place, code, text string)) {
	if at == nil {
		at = func(assignment) bound { return nil }
	}
	for _, codeText := range f.value(code, at(code)) {
		for _, textText := range f.value(text, at(text)) {
			add(f.position(text.expr), codeText, textText)
		}
	}
}

// givenValue is a value with what the parameters in it stand for.
type givenValue struct {
	assignment
	at bound
}

// given returns what the callers pass for a parameter, or the expression itself.
func given(info *types.Info, expr ast.Expr, at bound) givenValue {
	passed, ok := at[objectOf(info, expr)]
	if !ok || len(passed.exprs) != 1 {
		return givenValue{assignment{info: info, expr: expr}, at}
	}
	return given(passed.info, passed.exprs[0], passed.at)
}

// structOf returns the type of the struct that code and text are fields of.
func structOf(info *types.Info, code, text ast.Expr) (types.Type, bool) {
	one, isField := code.(*ast.SelectorExpr)
	other, isToo := text.(*ast.SelectorExpr)
	if !isField || !isToo || info.TypeOf(one.X) != info.TypeOf(other.X) {
		return nil, false
	}
	return info.TypeOf(one.X), true
}

// fieldPairs does the same as pairs for two fields of a struct type, wherever a
// value of it is written out or gets another code.
func (f *finder) fieldPairs(kind types.Type, code, text string, add func(place, code, text string)) {
	for _, file := range f.files {
		// field returns what a field has in a value that is written out.
		field := func(expr ast.Expr, name string) (assignment, bool) {
			item, ok := expr.(*ast.CompositeLit)
			if !ok || file.info.TypeOf(item) != kind {
				return assignment{}, false
			}
			value := fieldOf(item, name, -1)
			return assignment{info: file.info, expr: value}, value != nil
		}
		ast.Inspect(file.syntax, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.CompositeLit:
				one, isCode := field(node, code)
				other, isText := field(node, text)
				if isCode && isText {
					f.product(one, other, nil, add)
				} else if file.info.TypeOf(node) == kind {
					add(f.position(node), Unknown, Unknown)
				}
			case *ast.AssignStmt:
				for i, left := range node.Lhs {
					changed, ok := left.(*ast.SelectorExpr)
					if !ok || file.info.TypeOf(changed.X) != kind || changed.Sel.Name != code && changed.Sel.Name != text {
						continue
					}
					made := f.assigned[objectOf(file.info, changed.X)]
					if changed.Sel.Name == text || len(made) != 1 || len(node.Rhs) != len(node.Lhs) {
						add(f.position(node), Unknown, Unknown)
						continue
					}
					if other, ok := field(made[0].expr, text); ok {
						f.product(assignment{info: file.info, expr: node.Rhs[i]}, other, nil, add)
					} else {
						add(f.position(node), Unknown, Unknown)
					}
				}
			}
			return true
		})
	}
}
