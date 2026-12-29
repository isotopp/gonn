package docsource

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
)

// Message is a log message, with every level and field that some call gives it.
type Message struct {
	Text                   string
	Levels, Fields, Places []string
}

// logs has the functions of log/slog that log, which its Logger has as methods
// too, and the place of the message among their arguments.
var logs = map[string]int{
	"Debug": 0, "Info": 0, "Warn": 0, "Error": 0,
	"DebugContext": 1, "InfoContext": 1, "WarnContext": 1, "ErrorContext": 1,
	"Log": 2, "LogAttrs": 2,
}

const (
	howToLog  = `write it where it logs, as slog.Warn("text", "field", value)`
	howToHold = "a logger with fields goes into a new variable of the function that uses it, and only logs"
)

type logReader struct {
	*Source
	*types.Info
	listed map[string]Message
	used   map[string]int
	held   map[types.Object][]string // The fields of each logger from With.
	found  map[string]*Message
}

// Messages returns the log messages, sorted by their text. The rule is:
//
//   - What logs in log/slog is called, and never a value or behind an interface.
//     Package log is not used.
//   - The text is a constant.
//   - The level is the name of the function, a constant, or a call of a function of
//     this module that returns only constants.
//   - The fields are in the call: a constant name and a value, or a call of a
//     function of this module that returns only slog.Group("", ...) of such fields.
//   - A logger with fields comes from With into a new variable, and only logs. A new
//     logger has slog.DiscardHandler.
//
// listed has the calls that cannot keep it, by their text, or by the expression for
// it. An entry says what the rule cannot read, and no more.
func (s *Source) Messages(listed map[string]Message) ([]Message, error) {
	s.problems = nil
	std, err := s.imports.Import("log/slog")
	if err != nil {
		return nil, err
	}
	logger := types.NewPointer(std.Scope().Lookup("Logger").Type())
	r := logReader{Source: s, listed: listed, used: map[string]int{}, held: map[types.Object][]string{}, found: map[string]*Message{}}
	for _, f := range s.files {
		r.Info = f.info
		ast.PreorderStack(f.syntax, nil, func(node ast.Node, stack []ast.Node) bool {
			name, ok := node.(*ast.Ident)
			if !ok {
				return true
			}
			if _, ok := r.held[r.Uses[name]]; ok {
				method, ok := stack[len(stack)-1].(*ast.SelectorExpr)
				if !ok || !isLog(method.Sel.Name) {
					s.fail(name, howToHold)
				}
			}
			function, ok := r.Uses[name].(*types.Func)
			if !ok || function.Pkg() == nil {
				return true
			}
			switch receiver := function.Signature().Recv(); {
			case function.Pkg().Path() == "log/slog":
				r.use(name, stack)
			case function.Pkg().Path() == "log":
				s.fail(name, "package log: "+howToLog)
			case isLog(name.Name) && receiver != nil && types.IsInterface(receiver.Type()):
				method, _, _ := types.LookupFieldOrMethod(logger, true, nil, name.Name)
				if types.Identical(method.Type(), function.Type()) {
					s.fail(name, "a logger behind an interface: "+howToLog)
				}
			}
			return true
		})
	}
	for key := range listed {
		if r.used[key] != 1 {
			s.problems = append(s.problems, fmt.Errorf("the list has %q for one call, and there are %d", key, r.used[key]))
		}
	}
	var messages []Message
	for _, text := range slices.Sorted(maps.Keys(r.found)) {
		messages = append(messages, *r.found[text])
	}
	return messages, errors.Join(s.problems...)
}

func isLog(name string) bool {
	_, is := logs[name]
	return is
}

// use looks at one use of a function or method of log/slog.
func (r *logReader) use(name *ast.Ident, stack []ast.Node) {
	call, around := callOf(name, stack)
	if call == nil {
		r.fail(name, "slog.%s as a value: "+howToLog, name.Name)
		return
	}
	var with []string
	if method, ok := call.Fun.(*ast.SelectorExpr); ok && r.Selections[method] != nil {
		if r.Selections[method].Kind() == types.MethodExpr {
			r.fail(name, howToLog)
			return
		}
		if on, ok := method.X.(*ast.Ident); ok {
			with = r.held[r.Uses[on]]
		}
	}
	switch {
	case isLog(name.Name):
		r.message(call, name.Name, with)
	case name.Name == "With":
		fields, ok := r.fields(r.Info, call.Args)
		if made, isNew := around.(*ast.AssignStmt); ok && isNew && made.Tok == token.DEFINE && len(made.Lhs) == 1 {
			r.held[r.Defs[made.Lhs[0].(*ast.Ident)]] = fields
		} else {
			r.fail(name, howToHold+`; With has "field", value`)
		}
	case name.Name == "New" && types.ExprString(call.Args[0]) == "slog.DiscardHandler", name.Name == "Default", name.Name == "Group":
	default:
		r.fail(name, "slog.%s: use slog.Default(), and "+howToLog, name.Name)
	}
}

// message notes a log call. with has the fields of its logger.
func (r *logReader) message(call *ast.CallExpr, name string, with []string) {
	at := logs[name]
	key, hasText := text(r.Info, call.Args[at])
	if !hasText {
		key = types.ExprString(call.Args[at])
	}
	r.used[key]++
	listed := r.listed[key]
	levels, hasLevels := []string{strings.ToUpper(strings.TrimSuffix(name, "Context"))}, true
	if strings.HasPrefix(name, "Log") {
		levels, hasLevels = r.levels(call.Args[at-1])
	}
	fields, hasFields := r.fields(r.Info, call.Args[at+1:])
	hasFields = hasFields && !call.Ellipsis.IsValid()
	switch {
	case hasText == (listed.Text != ""):
		r.fail(call, "the text is on the list or a constant: write a call for each text")
	case hasLevels == (listed.Levels != nil):
		r.fail(call, "the level is on the list, a constant, or from a function that returns only constants")
	case hasFields == (listed.Fields != nil):
		r.fail(call, `the fields are on the list, or in the call as "field", value`)
	}
	if !hasText {
		key = listed.Text
	}
	if r.found[key] == nil {
		r.found[key] = &Message{Text: key}
	}
	message := r.found[key]
	message.Levels = union(message.Levels, levels, listed.Levels)
	message.Fields = union(message.Fields, with, fields, listed.Fields)
	message.Places = append(message.Places, r.place(call))
}

// levels returns the names of the levels that expr can be.
func (r *logReader) levels(expr ast.Expr) (levels []string, ok bool) {
	values, info := []ast.Expr{expr}, r.Info
	if r.Types[expr].Value == nil {
		values, info = r.returned(info, expr)
	}
	for _, value := range values {
		level, ok := map[string]string{"-4": "DEBUG", "0": "INFO", "4": "WARN", "8": "ERROR"}[fmt.Sprint(info.Types[value].Value)]
		if !ok {
			return nil, false
		}
		levels = append(levels, level)
	}
	return levels, len(levels) > 0
}

// fields returns the names of the fields among the arguments of a call, and
// whether they keep the rule.
func (r *logReader) fields(info *types.Info, args []ast.Expr) (fields []string, ok bool) {
	for len(args) > 0 {
		if name, ok := text(info, args[0]); ok && len(args) > 1 {
			fields, args = append(fields, name), args[2:]
			continue
		}
		values, in := r.returned(info, args[0])
		for _, value := range values {
			group, ok := value.(*ast.CallExpr)
			if !ok || group.Ellipsis.IsValid() || called(in, group) == nil || called(in, group).FullName() != "log/slog.Group" {
				return nil, false
			}
			name, _ := text(in, group.Args[0])
			more, ok := r.fields(in, group.Args[1:])
			if !ok || name != "" || in.Types[group.Args[0]].Value == nil {
				return nil, false
			}
			fields = append(fields, more...)
		}
		if len(values) == 0 {
			return nil, false
		}
		args = args[1:]
	}
	return fields, true
}

// returned returns what the function of this module that expr calls can return,
// or nothing if that is not in its return statements.
func (r *logReader) returned(info *types.Info, expr ast.Expr) (values []ast.Expr, in *types.Info) {
	call, ok := expr.(*ast.CallExpr)
	if !ok || called(info, call) == nil {
		return nil, nil
	}
	function := r.declared[called(info, call).FullName()]
	clear := function.body != nil
	if clear {
		ast.Inspect(function.body, func(node ast.Node) bool {
			if back, ok := node.(*ast.ReturnStmt); ok {
				clear = clear && len(back.Results) == 1
				values = append(values, back.Results...)
			}
			_, inner := node.(*ast.FuncLit)
			return !inner
		})
	}
	if !clear {
		return nil, nil
	}
	return values, function.info
}
