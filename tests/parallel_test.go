package tests

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Every test in this package calls t.Parallel, except the ones listed
// here, each with the reason it needs the test process or the machine to
// itself. Each test has its own site directory and listens on port 0, and
// gives its daemons their environment with setDaemonEnv, never t.Setenv.
//
// Go runs these serial tests one at a time before any parallel test
// starts, so each adds its whole time to the package's: keep the list
// short. TestEveryTestIsParallelOrSerial checks the list against the
// package's sources.
var serialTests = map[string]string{
	// waitForGoroutine reads the whole test process's goroutine dump;
	// another test's in-process filing through admission.Commit into
	// metadata.Record would match its first wait.
	"TestFilingThatLostTheRaceWithRetirementRetries": "waits on the test process's goroutine dump",
	// The load tests measure throughput, which other tests on the machine
	// would lower. They are skipped unless GONN_LOAD_ARTICLES is set.
	"TestTransitLoad": "measures throughput",
	"TestRelayLoad":   "measures throughput",
	// The test feeds articles for two seconds and asserts that rounds
	// came about once per interval and far less often than articles.
	// Under other tests' disk syncs the feed slows to a few articles per
	// interval, and the ratio no longer says anything about the rounds.
	"TestSyncRoundsFollowTheIntervalUnderASteadyFeed": "asserts on articles and rounds per wall time",
	// Linux only. The test counts the bytes a child reads under strace;
	// the child is this test binary rerun with GONN_RECOVERY_PROBE_*,
	// which TestRecoveryOpenSubprocess reads from the test process's own
	// environment.
	"TestRecoveryReadsFixedTails": "traces a child of the test binary",
	"TestRecoveryOpenSubprocess":  "reads the test process's environment",
}

// TestEveryTestIsParallelOrSerial checks that every top-level test of the
// package either calls t.Parallel or is listed in serialTests, and not
// both. It reads every Go file of the package, whatever its build tags.
func TestEveryTestIsParallelOrSerial(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	fset := token.NewFileSet()
	for _, file := range files {
		parsed, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") || fn.Name.Name == "TestMain" {
				continue
			}
			name := fn.Name.Name
			seen[name] = true
			_, serial := serialTests[name]
			switch parallel := callsParallel(fn); {
			case parallel && serial:
				t.Errorf("%s (%s) calls t.Parallel but is listed as serial", name, fset.Position(fn.Pos()))
			case !parallel && !serial:
				t.Errorf("%s (%s) neither calls t.Parallel nor is listed in serialTests", name, fset.Position(fn.Pos()))
			}
		}
	}
	var unknown []string
	for name := range serialTests {
		if !seen[name] {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	for _, name := range unknown {
		t.Errorf("serialTests lists %s, which is not a test of this package", name)
	}
}

// callsParallel reports whether one of the test's top-level statements is
// a call of Parallel on its *testing.T parameter.
func callsParallel(fn *ast.FuncDecl) bool {
	params := fn.Type.Params.List
	if len(params) != 1 || len(params[0].Names) != 1 {
		return false
	}
	param := params[0].Names[0].Name
	for _, stmt := range fn.Body.List {
		expr, ok := stmt.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := expr.X.(*ast.CallExpr)
		if !ok || len(call.Args) != 0 {
			continue
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Parallel" {
			continue
		}
		if recv, ok := sel.X.(*ast.Ident); ok && recv.Name == param {
			return true
		}
	}
	return false
}
