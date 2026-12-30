package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/control"
	"gonn/internal/metadata"
)

// journalFunc is a journal for tests.
type journalFunc func(context.Context, metadata.JournalEntry) error

func (f journalFunc) AddJournalEntry(ctx context.Context, entry metadata.JournalEntry) error {
	return f(ctx, entry)
}

// captureLog sends the default logger to a buffer. A test that uses it cannot be
// parallel.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

// The table of actions has those that the daemon carries out, and no others.
func TestTheTableHasTheActionsOfTheDaemon(t *testing.T) {
	t.Parallel()
	file, err := parser.ParseFile(token.NewFileSet(), "control.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	inCode := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || !slices.Contains([]string{"handleStructured", "handle", "handleLocked"}, fn.Name.Name) {
			continue
		}
		ast.Inspect(fn, func(node ast.Node) bool {
			if clause, ok := node.(*ast.CaseClause); ok {
				for _, expr := range clause.List {
					name, err := strconv.Unquote(expr.(*ast.BasicLit).Value)
					if err != nil {
						t.Fatal(err)
					}
					inCode[name] = true
				}
			}
			return true
		})
	}
	names := control.ActionNames()
	for name := range inCode {
		if !slices.Contains(names, name) {
			t.Errorf("the daemon has %s, which is not in the table, so it is refused", name)
		}
	}
	for _, name := range names {
		if !inCode[name] {
			t.Errorf("the table has %s, which the daemon does not carry out", name)
		}
		if action, _ := control.ActionOf(name); changesReaderPostPolicy(name) && action.Effect != control.Changes {
			t.Errorf("%s changes what posts are authorized under, but the table says that it only reads", name)
		}
	}
}

// commandRequests runs every command that talks to the daemon, some also with the
// flags that change the request, and returns the requests. Each password is
// sample-secret.
func commandRequests(t *testing.T) []control.Request {
	t.Helper()
	site := shortControlTestDir(t)
	path := filepath.Join(site, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	writeControlAddress(t, site, path)
	var mu sync.Mutex
	var requests []control.Request
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			var req control.Request
			if err := json.NewDecoder(conn).Decode(&req); err == nil {
				mu.Lock()
				requests = append(requests, req)
				mu.Unlock()
				_ = json.NewEncoder(conn).Encode(control.Response{Data: json.RawMessage("{}")})
			}
			_ = conn.Close()
		}
	}()
	key, err := filepath.Abs("../../internal/pgpcontrol/testdata/de.asc")
	if err != nil {
		t.Fatal(err)
	}
	commands := [][]string{
		{"group", "control", "key", "import", key, "--pattern", "de.*"},
		{"group", "control", "approve", "sample", "--applied"},
		{"group", "unknown", "create", "sample", "--like"},
		{"group", "add", "sample", "--description", "text", "--submission", "plain"},
		{"group", "junk", "enable", "--size", "1GiB"},
		{"storage", "buffer", "remove", "sample", "--automatic"},
		{"reader", "add", "sample", "--groups", "a", "--moderates", "b", "--password-file", "-"},
		{"peer", "inbound", "set", "sample", "sample", "--path-identity", "a", "--path-identity", "b", "--password-file", "-"},
		{"peer", "outbound", "set", "sample", "--tls-mode", "starttls", "--paused"},
		{"peer", "outbound", "set", "sample", "sample", "sample", "--connections", "2", "--tls-ca", "a", "--tls-name", "b", "--path-identity", "c", "--password-file", "-"},
		{"peer", "legacy", "inbound", "set", "sample", "192.0.2.1"},
		{"spam", "mode", "body", "drop", "--yes"},
		{"spam", "rule", "add", "sample", "--field", "body", "--pattern", "a", "--comment", "b"},
		{"spam", "rule", "add", "sample", "--field", "body", "--pattern", "a", "--action", "drop", "--yes"},
		{"spam", "rule", "set", "sample", "--until", "2027-01-31"},
		{"peer", "legacy", "outbound", "set", "sample", "192.0.2.1"},
	}
	for _, cmd := range runnablePaths(command()) {
		words := strings.Fields(cmd.CommandPath())[1:]
		if !slices.Contains([]string{"init", "serve", "version"}, words[0]) {
			commands = append(commands, append(words, sampleArgs(cmd)...))
		}
	}
	for _, args := range commands {
		root := command()
		root.SetOut(new(bytes.Buffer))
		root.SetErr(new(bytes.Buffer))
		root.SetIn(strings.NewReader("sample-secret\n"))
		if args[0] == "moderators" {
			root.SetIn(strings.NewReader("*:sample-secret@example.net\n"))
		}
		root.SetArgs(append([]string{"--site", site}, args...))
		// Some refuse the sample. What they sent counts, and the test sees what is missing.
		_ = root.ExecuteContext(t.Context())
	}
	mu.Lock()
	defer mu.Unlock()
	return requests
}

// This goes through all actions that change something, with what the commands send. The arguments fit the
// table, and no password gets into the journal or the log, also not with an error
// that quotes everything.
func TestNoActionEntersAPassword(t *testing.T) {
	logged := captureLog(t)
	var entered []metadata.JournalEntry
	s := &daemon{journal: journalFunc(func(_ context.Context, entry metadata.JournalEntry) error {
		entered = append(entered, entry)
		return errors.New("full")
	})}
	seen, secret := map[string]bool{}, map[string]bool{}
	for _, req := range commandRequests(t) {
		seen[req.Action] = true
		action, found := control.ActionOf(req.Action)
		if !found {
			t.Errorf("a command sends %s, which is not in the table", req.Action)
		}
		if action.Effect == control.Reads {
			continue
		}
		if !action.Fits(req.Args) {
			t.Errorf("the table has other arguments for %s than %q", req.Action, req.Args)
		}
		s.enter(t.Context(), control.ByCommand, req, "", "")
		if slices.Contains([]string{"group.apply", "motd.set", "moderators.set"}, req.Action) {
			continue // Long input, but no secret: an error may quote it.
		}
		if strings.Contains(strings.Join(req.Args, " "), "sample-secret") {
			secret[req.Action] = true
		}
		s.enter(t.Context(), control.ByCommand, req, "", fmt.Sprintf("refused: %q", req.Args))
	}
	// Only the web sends it. It does what the two commands in the script of a checkgroups do.
	seen["controlmsg.apply-checkgroups"] = true
	for _, name := range control.ActionNames() {
		if action, _ := control.ActionOf(name); action.Effect != control.Reads && !seen[name] {
			t.Errorf("no command of this test sends %s", name)
		}
	}
	want := []string{"admin.add", "admin.rotate", "peer.inbound.set", "peer.outbound.set", "peer.user.add", "peer.user.rotate", "user.add", "user.rotate"}
	for _, name := range want {
		if !secret[name] {
			t.Errorf("the test sent no password with %s", name)
		}
	}
	if len(secret) != len(want) {
		t.Errorf("passwords in %v; want them in %v", secret, want)
	}
	for _, entry := range entered {
		if text := fmt.Sprintf("%+v", entry); strings.Contains(text, "sample-secret") {
			t.Errorf("in the journal: %s", text)
		}
	}
	if strings.Contains(logged.String(), "sample-secret") {
		t.Errorf("in the log:\n%s", logged)
	}
}

// A change is entered with who asked, also if it failed. That happens without the
// daemon's mutex, and the reply is the same if it does not work.
func TestAChangeIsEnteredOutsideTheMutex(t *testing.T) {
	logged := captureLog(t)
	var entered []metadata.JournalEntry
	s := &daemon{}
	s.journal = journalFunc(func(ctx context.Context, entry metadata.JournalEntry) error {
		if !s.mu.TryLock() {
			t.Error("the journal is written under the daemon's mutex")
		} else {
			s.mu.Unlock()
		}
		if ctx.Err() != nil {
			t.Error("a change is not entered when gonn stops")
		}
		entered = append(entered, entry)
		return errors.New("disk full")
	})
	stopped, stop := context.WithCancel(t.Context())
	stop()
	req := control.Request{Action: "peer.inbound.remove", Args: []string{"no\nbody"}}
	resp := s.respond(stopped, "kris", req)
	if _, want := s.run(t.Context(), "kris", req); want == nil || resp.Error != want.Error() {
		t.Errorf("reply %+v; want the error %v", resp, want)
	}
	if len(entered) != 1 || entered[0].By != "kris" || entered[0].Action != "peer.inbound.remove" || !slices.Equal(entered[0].About, []string{"no\nbody"}) ||
		entered[0].Error != resp.Error || time.Since(entered[0].At) > time.Minute {
		t.Errorf("entered %+v", entered)
	}
	for _, want := range []string{
		`level=INFO msg="site changed" by=kris action=peer.inbound.remove about="no\nbody" result=` + strconv.Quote(resp.Error) + "\n",
		`level=WARN msg="write the journal of changes" action=peer.inbound.remove error="disk full"` + "\n",
	} {
		if !strings.Contains(logged.String(), want) {
			t.Errorf("the log lacks %s:\n%s", want, logged)
		}
	}

	entered = nil
	s.respond(t.Context(), "kris", control.Request{Action: "motd.show"})
	if resp := s.respond(t.Context(), "kris", control.Request{Action: "nope"}); resp.Error != `unknown control action "nope"` {
		t.Errorf("an unknown action: %+v", resp)
	}
	if len(entered) != 0 {
		t.Errorf("entered %+v, but nothing was to be changed", entered)
	}
}

// An action that was cut short is entered as stopped, with who or what did that and what
// else its error says. One that failed before that has failed.
func TestAChangeThatWasStoppedSaysSo(t *testing.T) {
	captureLog(t)
	var entered []metadata.JournalEntry
	s := &daemon{journal: journalFunc(func(_ context.Context, entry metadata.JournalEntry) error {
		entered = append(entered, entry)
		return nil
	})}
	ended := func(cause error) context.Context {
		ctx, stop := context.WithCancelCause(t.Context())
		stop(cause)
		return ctx
	}
	byZoe, withGonn := ended(errors.New("stopped by zoe")), ended(errors.New("terminated signal received"))
	cleared := fmt.Errorf("5 articles cleared: %w", context.Canceled)
	for _, c := range []struct {
		ctx     context.Context
		err     error
		want    string
		stopped bool
	}{
		{byZoe, cleared, "stopped by zoe: 5 articles cleared", true},
		{byZoe, context.Canceled, "stopped by zoe", true},
		{byZoe, errors.New("damaged\nmetadata: context canceled"), "damaged\nmetadata: stopped by zoe", false},
		{withGonn, cleared, "stopped with gonn (terminated signal received): 5 articles cleared", true},
		{t.Context(), cleared, "5 articles cleared: context canceled", false},
		{byZoe, nil, "", false},
	} {
		entered = nil
		s.enterResult(c.ctx, "kris", control.Request{Action: "storage.buffer.drain", Args: []string{"b1"}}, "", c.err)
		if got := entered[0].Error; got != c.want || wasStopped(got) != c.stopped {
			t.Errorf("%v: %q, stopped %v; want %q", c.err, got, wasStopped(got), c.want)
		}
	}
}

// Somebody wants to know what came of an expiry or a check, also later.
func TestTheResultOfAMaintenanceJobIsEntered(t *testing.T) {
	captureLog(t)
	var entered []metadata.JournalEntry
	s := &daemon{journal: journalFunc(func(_ context.Context, entry metadata.JournalEntry) error {
		entered = append(entered, entry)
		return nil
	})}
	s.enterResult(t.Context(), "kris", control.Request{Action: "storage.check"}, "metadata ok\narticles ok\n", nil)
	s.enterResult(t.Context(), "kris", control.Request{Action: "operator.expire"}, "cleared "+strings.Repeat("ü", control.MaxText), nil)
	s.enterResult(t.Context(), "kris", control.Request{Action: "reload"}, "reloaded site configuration\n", nil)
	if entered[0].Details != "metadata ok; articles ok" || !strings.HasPrefix(entered[1].Details, "cleared ü") || len(entered[1].Details) > control.MaxText || entered[2].Details != "" {
		t.Errorf("entered %+v", entered)
	}
}

// A check changes nothing, but how it ended is worth keeping. The log does not call it
// a change.
func TestAChecksEndIsEntered(t *testing.T) {
	logged := captureLog(t)
	var entered []metadata.JournalEntry
	s := &daemon{journal: journalFunc(func(_ context.Context, entry metadata.JournalEntry) error {
		entered = append(entered, entry)
		return nil
	})}
	// There is no mail server.
	resp := s.respond(t.Context(), "kris", control.Request{Action: "mail.check", Args: []string{"zoe@example.net"}})
	if len(entered) != 1 || entered[0].Action != "mail.check" || entered[0].By != "kris" || entered[0].Error == "" || entered[0].Error != resp.Error ||
		entered[0].Details != "to=zoe@example.net" {
		t.Errorf("entered %+v", entered)
	}
	if want := `msg="site checked" by=kris action=mail.check result=` + strconv.Quote(resp.Error) + "\n"; !strings.Contains(logged.String(), want) {
		t.Errorf("the log lacks %s:\n%s", want, logged)
	}
}

// Whoever asks through the socket is control.ByCommand, and cannot say otherwise.
func TestTheSocketCannotNameTheCaller(t *testing.T) {
	captureLog(t)
	path := filepath.Join(shortControlTestDir(t), "control.sock")
	socket, err := listenControl(path)
	if err != nil {
		t.Fatal(err)
	}
	var entered []metadata.JournalEntry
	s := &daemon{socket: socket, journal: journalFunc(func(_ context.Context, entry metadata.JournalEntry) error {
		entered = append(entered, entry)
		return nil
	})}
	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- s.serve(ctx) }()
	ask := func(request string) (resp control.Response) {
		conn, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.Write([]byte(request)); err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(conn).Decode(&resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}
	if resp := ask(`{"action":"peer.inbound.remove","args":["a"],"by":"kris"}`); !strings.Contains(resp.Error, `unknown field "by"`) {
		t.Errorf("a request with a caller: %+v", resp)
	}
	if resp := ask(`{"action":"peer.inbound.remove","args":["b"]}`); resp.Error == "" {
		t.Error("a peer that is not there was paused")
	}
	cancel()
	if err := <-served; err != nil {
		t.Error(err)
	}
	if len(entered) != 1 || entered[0].By != "command" || entered[0].About[0] != "b" {
		t.Errorf("entered %+v", entered)
	}
}

func TestTheChangeLogAsText(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 30, 14, 3, 5, 0, time.UTC)
	log := changeLog{Entries: []loggedChange{
		{Time: at, By: "kris", Action: "group.apply", About: []string{"local.a", "local.b"}, AboutCount: 5, Details: "changes=5"},
		{Time: at, By: "command", Action: "group.remove", About: []string{"a\x1b[2J"}, AboutCount: 1, Error: "line 1\nline 2"},
		{Time: at, By: "command", Action: "reload", About: []string{}},
		{Time: at, By: "kris", Action: "storage.check", About: []string{}, Error: "stopped by zoe", Stopped: true},
	}}
	want := "2026-12-30T14:03:05Z\tkris\tgroup.apply\tlocal.a, local.b and 3 more\tchanges=5\tdone\n" +
		"2026-12-30T14:03:05Z\tcommand\tgroup.remove\t" + `"a\x1b[2J"` + "\t-\tfailed: " + `"line 1\nline 2"` + "\n" +
		"2026-12-30T14:03:05Z\tcommand\treload\t-\t-\tdone\n" +
		"2026-12-30T14:03:05Z\tkris\tstorage.check\t-\t-\tstopped by zoe\n"
	if got := log.Text(); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
	if got := (changeLog{}).Text(); got != "no entries\n" {
		t.Errorf("an empty log: %q", got)
	}
}

func TestReadJournalRefusesWrongArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"", "", "0"}, {"", "", "-1"}, {"", "", "x"},
		{"", "", "1", "since"}, {"", "", "1", "no-such", "x"}, {"", "", "1", "since", "yesterday"}, {"", "", "1", "until", "2026-12-30"},
		{"", "", "1", "before", "0"}, {"", "", "1", "before", "x"}} {
		if _, err := (&daemon{}).readJournal(t.Context(), args); err == nil {
			t.Errorf("%q was taken", args)
		}
	}
}

func TestReadJournalFilters(t *testing.T) {
	t.Parallel()
	store, err := metadata.Open(t.Context(), filepath.Join(t.TempDir(), metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	at := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	for i, action := range []string{"reload", "group.add", "reload", "reload"} {
		if err := store.AddJournalEntry(t.Context(), metadata.JournalEntry{At: at.Add(time.Duration(i) * time.Minute), By: "kris", Action: action}); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		options []string
		want    []int64
	}{
		{nil, []int64{4, 3, 2, 1}},
		{[]string{"action", "reload"}, []int64{4, 3, 1}},
		{[]string{"action", "reload", "before", "4"}, []int64{3, 1}},
		{[]string{"since", "2026-12-30T15:01:00+01:00", "until", "2026-12-30T14:03:00Z"}, []int64{3, 2}},
		{[]string{"since", "", "until", "", "before", "", "action", ""}, []int64{4, 3, 2, 1}},
	} {
		log, err := (&daemon{controls: store}).readJournal(t.Context(), append([]string{"", "", "50"}, test.options...))
		if err != nil {
			t.Fatal(err)
		}
		got := []int64{}
		for _, entry := range log.Entries {
			got = append(got, entry.ID)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%q gives %v; want %v", test.options, got, test.want)
		}
	}
}

func TestTheTimesOfAdminLog(t *testing.T) {
	t.Parallel()
	zone := time.FixedZone("", 3600)
	now := time.Date(2026, 12, 30, 14, 5, 0, 0, zone)
	for text, want := range map[string]string{
		"":                          "",
		"2026-12-30T14:03:05Z":      "2026-12-30T14:03:05Z",
		"2026-12-30T14:03:05+02:00": "2026-12-30T12:03:05Z",
		"2026-12-30":                "2026-12-29T23:00:00Z", // Midnight here.
		"90m":                       "2026-12-30T11:35:00Z",
	} {
		if got, err := parseLogTime("since", text, now); err != nil || got != want {
			t.Errorf("%q is %q, %v; want %q", text, got, err, want)
		}
	}
	for _, text := range []string{"yesterday", "-1h", "0s", "2026-13-01", "2026-12-30 14:00", "7"} {
		if _, err := parseLogTime("since", text, now); err == nil || !strings.Contains(err.Error(), "--since") {
			t.Errorf("%q: %v", text, err)
		}
	}
	root := command()
	root.SetOut(new(bytes.Buffer))
	root.SetErr(new(bytes.Buffer))
	root.SetArgs([]string{"--site", t.TempDir(), "admin", "log", "--until", "yesterday"})
	if err := root.ExecuteContext(t.Context()); exitCode(err) != 2 {
		t.Errorf("a wrong time: %v", err)
	}
}
