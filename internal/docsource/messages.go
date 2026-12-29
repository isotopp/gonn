package docsource

import (
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// Message is a log message, with every level and field that some call gives it.
// A field in a group is written group.field, as in the log.
type Message struct {
	Text           string
	Levels, Fields []string
	Places         []string
}

// logCalls has the functions of log/slog that log, which its Logger has as
// methods too, and the place of the message among their arguments. The level is
// the name of the function, or the argument before the message.
var logCalls = map[string]int{
	"Debug": 0, "Info": 0, "Warn": 0, "Error": 0,
	"DebugContext": 1, "InfoContext": 1, "WarnContext": 1, "ErrorContext": 1,
	"Log": 2, "LogAttrs": 2,
}

// silent has the other functions of log/slog that the code may use: they log
// nothing and add no field. Anything else is an error, so that no message is
// overlooked.
var silent = []string{"New", "Default", "With", "Group", "String", "Int", "Int64", "Uint64", "Bool", "Any", "Duration", "Time", "Float64"}

// Messages returns the log messages, sorted by their text.
func (s *Source) Messages() ([]Message, error) {
	var problems []error
	byText := map[string]*Message{}
	for _, f := range s.files {
		ast.Inspect(f.syntax, func(node ast.Node) bool {
			made, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			pkg, name := calledPackage(f.info, made)
			fail := func(format string, args ...any) {
				problems = append(problems, fmt.Errorf("%s: %s", s.position(made), fmt.Sprintf(format, args...)))
			}
			at, logs := logCalls[name]
			switch {
			case pkg == "log":
				fail("log.%s instead of log/slog", name)
				return true
			case pkg != "log/slog" || slices.Contains(silent, name):
				return true
			case !logs:
				fail("docsource does not know what slog.%s does", name)
				return true
			}
			find := s.finder()
			levels := []string{strings.ToUpper(strings.TrimSuffix(name, "Context"))}
			if name == "Log" || name == "LogAttrs" {
				levels = find.texts(f.info, made.Args[at-1], nil)
			}
			fields, err := find.fields(f.info, made.Args[at+1:], made.Ellipsis.IsValid(), nil)
			if err != nil {
				fail("%v", err)
			}
			more, err := find.ofLogger(f.info, made.Fun, nil)
			if err != nil {
				fail("%v", err)
			}
			fields = append(more, fields...)
			if slices.Contains(levels, Unknown) || len(levels) == 0 {
				fail("the level of the message is not known")
			}
			for _, text := range find.texts(f.info, made.Args[at], nil) {
				if strings.Trim(text, Unknown+" ") == "" {
					fail("the text of the message is not known")
					continue
				}
				message := byText[text]
				if message == nil {
					message = &Message{Text: text}
					byText[text] = message
				}
				message.Levels = unique(append(message.Levels, levels...))
				message.Fields = unique(append(message.Fields, fields...))
				message.Places = append(message.Places, s.position(made))
			}
			return true
		})
	}
	var messages []Message
	for _, message := range byText {
		messages = append(messages, *message)
	}
	slices.SortFunc(messages, func(a, b Message) int { return strings.Compare(a.Text, b.Text) })
	return messages, errors.Join(problems...)
}

// calledPackage returns the package and the name of the function or method that
// a call names.
func calledPackage(info *types.Info, call *ast.CallExpr) (pkg, name string) {
	called := calledName(call)
	if called == nil {
		return "", ""
	}
	function, ok := info.Uses[called].(*types.Func)
	if !ok || function.Pkg() == nil {
		return "", ""
	}
	return function.Pkg().Path(), function.Name()
}

// fields returns the names of the fields that the arguments of a log call give:
// pairs of a name and a value, and values of slog.Attr.
func (f *finder) fields(info *types.Info, args []ast.Expr, spread bool, at bound) ([]string, error) {
	var fields []string
	for i := 0; i < len(args); i++ {
		if spread && i == len(args)-1 {
			more, err := f.listed(info, args[i], at)
			return append(fields, more...), err
		}
		switch kind := info.TypeOf(args[i]); {
		case types.TypeString(kind, nil) == "log/slog.Attr":
			more, err := f.attribute(info, args[i], at)
			if err != nil {
				return nil, err
			}
			fields = append(fields, more...)
		case types.Identical(types.Default(kind), types.Typ[types.String]):
			fields = append(fields, f.texts(info, args[i], at)...)
			i++
		default:
			return nil, fmt.Errorf("%s: a log field without a name", f.position(args[i]))
		}
	}
	return fields, nil
}

// attribute returns the field, or the fields of the group, in a slog.Attr.
func (f *finder) attribute(info *types.Info, expr ast.Expr, at bound) ([]string, error) {
	made, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil, fmt.Errorf("%s: docsource cannot follow this slog.Attr", f.position(expr))
	}
	switch pkg, name := calledPackage(info, made); {
	case pkg == "log/slog" && name != "Group":
		return f.texts(info, made.Args[0], at), nil
	case pkg == "log/slog":
		fields, err := f.fields(info, made.Args[1:], made.Ellipsis.IsValid(), at)
		var named []string
		for _, group := range f.texts(info, made.Args[0], at) {
			for _, field := range fields {
				if group != "" { // Without a name, its fields stand for themselves.
					field = group + "." + field
				}
				named = append(named, field)
			}
		}
		return named, err
	}
	function := f.functions[callee(call{info, made})]
	if function == nil {
		return nil, fmt.Errorf("%s: docsource cannot follow this slog.Attr", f.position(expr))
	}
	var fields []string
	var problems []error
	function.returns(func(results []ast.Expr) {
		more, err := f.attribute(function.info, results[0], function.bind(call{info, made}, at))
		fields, problems = append(fields, more...), append(problems, err)
	})
	return fields, errors.Join(problems...)
}

// listed returns the names of the fields in a list of arguments for a log call.
func (f *finder) listed(info *types.Info, expr ast.Expr, at bound) ([]string, error) {
	switch expr := expr.(type) {
	case *ast.CompositeLit:
		return f.fields(info, expr.Elts, false, at)
	case *ast.CallExpr:
		if name, ok := expr.Fun.(*ast.Ident); ok {
			if _, builtin := info.Uses[name].(*types.Builtin); builtin && name.Name == "make" {
				return nil, nil
			} else if builtin && name.Name == "append" {
				fields, err := f.listed(info, expr.Args[0], at)
				if err != nil {
					return nil, err
				}
				more, err := f.fields(info, expr.Args[1:], expr.Ellipsis.IsValid(), at)
				return append(fields, more...), err
			}
		}
		c := call{info, expr}
		if function := f.functions[callee(c)]; function != nil {
			var fields []string
			var problems []error
			function.returns(func(results []ast.Expr) {
				more, err := f.listed(function.info, results[0], function.bind(c, at))
				fields, problems = append(fields, more...), append(problems, err)
			})
			return fields, errors.Join(problems...)
		}
	case *ast.Ident:
		object := objectOf(info, expr)
		leave, ok := f.enter(object)
		if !ok {
			return nil, nil // It grows out of itself.
		}
		defer leave()
		var fields []string
		place, isParam := f.params[object]
		if isParam {
			for _, passed := range f.arguments(object, place, at) {
				if passed.info == nil {
					return nil, fmt.Errorf("%s: not all callers that give these log fields are known", f.position(expr))
				}
				more, err := f.fields(passed.info, passed.exprs, passed.spread, passed.at)
				if err != nil {
					return nil, err
				}
				fields = append(fields, more...)
			}
		}
		if !isParam && len(f.assigned[object]) == 0 {
			break
		}
		for _, value := range f.assigned[object] {
			if value.expr == nil {
				return nil, fmt.Errorf("%s: docsource cannot follow these log fields", f.position(value.stmt))
			}
			more, err := f.listed(value.info, value.expr, at)
			if err != nil {
				return nil, err
			}
			fields = append(fields, more...)
		}
		return fields, nil
	}
	return nil, fmt.Errorf("%s: docsource cannot follow these log fields", f.position(expr))
}

// ofLogger returns the names of the fields that the logger of a log call has
// from With: fun is what is called. A logger with fields has to stay in a
// variable or go straight into a call, or its messages would lack them here.
func (f *finder) ofLogger(info *types.Info, fun ast.Expr, at bound) ([]string, error) {
	method, ok := fun.(*ast.SelectorExpr)
	if !ok || info.Selections[method] == nil {
		return nil, nil // A function of the package.
	}
	return f.logger(info, method.X, at)
}

func (f *finder) logger(info *types.Info, expr ast.Expr, at bound) ([]string, error) {
	switch expr := expr.(type) {
	case *ast.CallExpr:
		pkg, name := calledPackage(info, expr)
		if pkg != "log/slog" {
			return nil, fmt.Errorf("%s: docsource cannot follow this logger", f.position(expr))
		}
		if name != "With" {
			return nil, nil
		}
		fields, err := f.ofLogger(info, expr.Fun, at)
		if err != nil {
			return nil, err
		}
		more, err := f.fields(info, expr.Args, expr.Ellipsis.IsValid(), at)
		return append(fields, more...), err
	case *ast.Ident:
		object := objectOf(info, expr)
		leave, ok := f.enter(object)
		if !ok {
			return nil, nil
		}
		defer leave()
		var fields []string
		if place, ok := f.params[object]; ok {
			for _, passed := range f.arguments(object, place, at) {
				if len(passed.exprs) != 1 {
					return nil, fmt.Errorf("%s: not all callers that give this logger are known", f.position(expr))
				}
				more, err := f.logger(passed.info, passed.exprs[0], passed.at)
				if err != nil {
					return nil, err
				}
				fields = append(fields, more...)
			}
		}
		for _, value := range f.assigned[object] {
			if value.expr == nil {
				return nil, fmt.Errorf("%s: docsource cannot follow this logger", f.position(value.stmt))
			}
			more, err := f.logger(value.info, value.expr, at)
			if err != nil {
				return nil, err
			}
			fields = append(fields, more...)
		}
		return fields, nil
	case *ast.SelectorExpr:
		return f.kept(info, expr)
	}
	return nil, fmt.Errorf("%s: docsource cannot follow this logger", f.position(expr))
}

// kept returns no field for a logger in a struct, if none with fields is ever put
// into one.
func (f *finder) kept(info *types.Info, field *ast.SelectorExpr) ([]string, error) {
	for _, file := range f.files {
		var with ast.Node
		held := map[ast.Expr]bool{} // Calls of With that logger can follow.
		ast.Inspect(file.syntax, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.AssignStmt:
				for i, value := range node.Rhs {
					if len(node.Rhs) == len(node.Lhs) && objectOf(file.info, node.Lhs[i]) != nil {
						held[value] = true
					}
				}
			case *ast.SelectorExpr:
				held[node.X] = true
			case *ast.CallExpr:
				if pkg, name := calledPackage(file.info, node); pkg == "log/slog" && name == "With" && !held[node] {
					with = node
				}
			}
			return true
		})
		if with != nil {
			return nil, fmt.Errorf("%s: this logger with fields may be the one in %s", f.position(with), f.position(field))
		}
	}
	return nil, nil
}
