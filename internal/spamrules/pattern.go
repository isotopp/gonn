package spamrules

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
)

// flags go before each pattern. Case makes no difference, and ^ and $ are the
// beginning and the end of a line. A pattern can change that with (?-i) and (?-m).
const flags = "(?im)"

// compilePattern makes the pattern of a rule ready.
func (r *rule) compilePattern() error {
	if r.Pattern == "" {
		return errors.New("it needs a pattern")
	}
	if err := checkText("pattern", r.Pattern, MaxPattern); err != nil {
		return err
	}
	parsed, err := syntax.Parse(flags+r.Pattern, syntax.Perl)
	if err != nil {
		var invalid *syntax.Error
		if errors.As(err, &invalid) {
			text := "the pattern is not a regular expression: " + invalid.Code.String()
			if part := strings.TrimPrefix(invalid.Expr, flags); part != "" { // Nobody wrote the flags.
				text += ": " + part
			}
			return errors.New(text)
		}
		return fmt.Errorf("the pattern is not a regular expression: %w", err)
	}
	parsed = parsed.Simplify()
	program, err := syntax.Compile(parsed)
	if err != nil {
		return fmt.Errorf("the pattern cannot be compiled: %w", err)
	}
	if r.size = len(program.Inst); r.size > maxProgram {
		return fmt.Errorf("the pattern is too large: it has %d instructions once compiled, and at most %d are allowed; use several rules", r.size, maxProgram)
	}
	if r.pattern, err = regexp.Compile(flags + r.Pattern); err != nil {
		return err
	}
	// So a field that an article does not have fits no rule.
	if r.pattern.MatchString("") {
		return errors.New("the pattern fits an empty text, and so every article; for any text that is not empty, use a dot")
	}
	r.literals, r.exact = literalsOf(parsed)
	return nil
}
