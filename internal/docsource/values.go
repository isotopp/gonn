package docsource

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"log/slog"
	"maps"
	"regexp"
)

// bound is what the parameters of a function stand for at one of its calls.
type bound map[types.Object]argument

// argument is what a caller passes: one expression, or several for a variadic
// parameter. None at all is not known.
type argument struct {
	info  *types.Info
	exprs []ast.Expr
	// spread is set if the last expression is a list that the caller passes on.
	spread bool
	at     bound
}

// finder follows expressions. following has what it is at, so that a variable
// that is made from itself ends.
type finder struct {
	*Source
	following map[any]bool
}

func (s *Source) finder() *finder { return &finder{s, map[any]bool{}} }

// enter reports whether to follow what, and leaves it again with leave.
func (f *finder) enter(what any) (leave func(), ok bool) {
	if f.following[what] {
		return nil, false
	}
	f.following[what] = true
	return func() { delete(f.following, what) }, true
}

var verb = regexp.MustCompile(`%[-+# 0]*[0-9]*(\.[0-9]+)?(\[[0-9]+\])?[a-zA-Z]`)

// texts returns the texts that a value can have. Numbers are in decimal, and a
// slog.Level is its name.
func (f *finder) texts(info *types.Info, expr ast.Expr, at bound) []string {
	if known := info.Types[expr]; known.Value != nil {
		switch known.Value.Kind() {
		case constant.String:
			return []string{constant.StringVal(known.Value)}
		case constant.Int:
			if types.TypeString(known.Type, nil) == "log/slog.Level" {
				level, _ := constant.Int64Val(known.Value)
				return []string{slog.Level(level).String()}
			}
			return []string{known.Value.ExactString()}
		}
		return []string{Unknown}
	}
	switch expr := expr.(type) {
	case *ast.ParenExpr:
		return f.texts(info, expr.X, at)
	case *ast.BinaryExpr:
		if expr.Op != token.ADD {
			break
		}
		var sums []string
		for _, left := range f.texts(info, expr.X, at) {
			for _, right := range f.texts(info, expr.Y, at) {
				sums = append(sums, left+right)
			}
		}
		return unique(sums)
	case *ast.Ident:
		return f.named(objectOf(info, expr), at)
	case *ast.SelectorExpr:
		return f.ofList(info, expr, at)
	case *ast.CallExpr:
		if info.Types[expr.Fun].IsType() {
			return f.texts(info, expr.Args[0], at)
		}
		return f.results(call{info, expr}, 0, at)
	}
	return []string{Unknown}
}

// named returns the texts of a variable or a parameter.
func (f *finder) named(object types.Object, at bound) []string {
	if object == nil {
		return []string{Unknown}
	}
	leave, ok := f.enter(object)
	if !ok {
		return nil
	}
	defer leave()
	var texts []string
	if place, ok := f.params[object]; ok {
		arguments := f.arguments(object, place, at)
		if len(arguments) == 0 {
			texts = append(texts, Unknown)
		}
		for _, passed := range arguments {
			if len(passed.exprs) != 1 {
				texts = append(texts, Unknown)
				continue
			}
			texts = append(texts, f.texts(passed.info, passed.exprs[0], passed.at)...)
		}
	}
	values := f.assigned[object]
	if len(values) == 0 && texts == nil {
		return []string{Unknown}
	}
	for _, value := range values {
		texts = append(texts, f.value(value, at)...)
	}
	return unique(texts)
}

// value returns the texts of an assigned value.
func (f *finder) value(value assignment, at bound) []string {
	if value.expr == nil {
		return []string{Unknown}
	}
	if made, ok := value.expr.(*ast.CallExpr); ok && !value.info.Types[made.Fun].IsType() {
		return f.results(call{value.info, made}, value.index, at)
	}
	return f.texts(value.info, value.expr, at)
}

// arguments returns what a parameter stands for: what at says, else what each
// caller passes. A nil one stands for callers that are not known.
func (f *finder) arguments(object types.Object, place param, at bound) []argument {
	if passed, ok := at[object]; ok {
		return []argument{passed}
	}
	function := f.functions[place.function]
	var all []argument
	for _, call := range f.calls[place.function] {
		all = append(all, function.bind(call, nil)[object])
	}
	if f.otherCallers(place.function) {
		all = append(all, argument{})
	}
	return all
}

// bind returns what the parameters stand for at a call.
func (fn *function) bind(c call, at bound) bound {
	passed := bound{}
	for i, object := range fn.params {
		switch {
		case object == nil:
		case fn.variadic && i == len(fn.params)-1:
			passed[object] = argument{c.info, c.expr.Args[min(i, len(c.expr.Args)):], c.expr.Ellipsis.IsValid(), at}
		case len(fn.params) == len(c.expr.Args) || fn.variadic && i < len(c.expr.Args):
			passed[object] = argument{c.info, c.expr.Args[i : i+1], false, at}
		default:
			passed[object] = argument{} // One call gives all of them.
		}
	}
	return passed
}

// results returns the texts of a call's result number index.
func (f *finder) results(c call, index int, at bound) []string {
	key := callee(c)
	if key == "fmt.Sprintf" {
		var texts []string
		for _, format := range f.texts(c.info, c.expr.Args[0], at) {
			texts = append(texts, verb.ReplaceAllString(format, Unknown))
		}
		return texts
	}
	function := f.functions[key]
	if function == nil {
		return []string{Unknown}
	}
	leave, ok := f.enter(key)
	if !ok {
		return nil
	}
	defer leave()
	passed := function.bind(c, at)
	var texts []string
	function.returns(func(result []ast.Expr) {
		switch {
		case index < len(result):
			texts = append(texts, f.texts(function.info, result[index], passed)...)
		case len(result) == 1: // The results of another call.
			texts = append(texts, f.value(assignment{info: function.info, expr: result[0], index: index}, passed)...)
		case index < len(function.results):
			texts = append(texts, f.named(function.results[index], passed)...)
		}
	})
	return unique(texts)
}

// returns calls each with the values of every return statement of a function,
// but not of those inside it.
func (fn *function) returns(each func(results []ast.Expr)) {
	ast.Inspect(fn.body, func(node ast.Node) bool {
		if statement, ok := node.(*ast.ReturnStmt); ok {
			each(statement.Results)
		}
		_, inner := node.(*ast.FuncLit)
		return !inner
	})
}

// ofList returns the texts of a field of a loop's variable, if the loop runs
// over a list of structs that is written out.
func (f *finder) ofList(info *types.Info, field *ast.SelectorExpr, at bound) []string {
	unknown := []string{Unknown}
	selected, values := info.Selections[field], f.assigned[objectOf(info, field.X)]
	if selected == nil || len(selected.Index()) != 1 || len(values) != 1 {
		return unknown
	}
	loop, ok := values[0].stmt.(*ast.RangeStmt)
	if !ok {
		return unknown
	}
	list, ok := loop.X.(*ast.CompositeLit)
	if !ok {
		return unknown
	}
	var texts []string
	for _, element := range list.Elts {
		item, ok := element.(*ast.CompositeLit)
		if !ok {
			return unknown
		}
		value := fieldOf(item, field.Sel.Name, selected.Index()[0])
		if value == nil {
			return unknown
		}
		texts = append(texts, f.texts(info, value, at)...)
	}
	return unique(texts)
}

// fieldOf returns the value of a field in a struct that is written out, or nil.
func fieldOf(item *ast.CompositeLit, name string, index int) ast.Expr {
	for i, element := range item.Elts {
		pair, named := element.(*ast.KeyValueExpr)
		switch {
		case !named && i == index:
			return element
		case named:
			if key, ok := pair.Key.(*ast.Ident); ok && key.Name == name {
				return pair.Value
			}
		}
	}
	return nil
}

// contexts returns what the parameters in exprs stand for, once for each way
// that the callers lead here. So two parameters that belong together are not
// mixed up between callers.
func (f *finder) contexts(info *types.Info, exprs []ast.Expr, at bound) []bound {
	var key any
	var used []int
	for _, expr := range exprs {
		ast.Inspect(expr, func(node ast.Node) bool {
			if name, ok := node.(*ast.Ident); ok {
				object := objectOf(info, name)
				place, ok := f.params[object]
				if _, known := at[object]; ok && !known && (key == nil || key == place.function) {
					key = place.function
					used = append(used, place.index)
				}
			}
			return true
		})
	}
	if key == nil {
		return []bound{at}
	}
	leave, ok := f.enter(key)
	if !ok {
		return nil
	}
	defer leave()
	function := f.functions[key]
	var all []bound
	for _, c := range f.calls[key] {
		var passed []ast.Expr
		for _, i := range used {
			passed = append(passed, c.expr.Args[min(i, len(c.expr.Args)):min(i+1, len(c.expr.Args))]...)
		}
		for _, outer := range f.contexts(c.info, passed, nil) {
			here := function.bind(c, outer)
			maps.Copy(here, at)
			all = append(all, here)
		}
	}
	if len(f.calls[key]) == 0 || f.otherCallers(key) {
		here := bound{}
		for _, object := range function.params {
			if object != nil {
				here[object] = argument{}
			}
		}
		maps.Copy(here, at)
		all = append(all, here)
	}
	return all
}
