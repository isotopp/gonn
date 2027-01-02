package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/password"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/spamdesk"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/storage"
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

// Each action is described in internal/control, and carried out here.
func TestTheTableHasTheActionsOfTheDaemon(t *testing.T) {
	t.Parallel()
	for name, carriedOut := range daemonActions {
		action, found := control.ActionOf(name)
		if !found {
			t.Errorf("the daemon has %s, which is not in the table of internal/control, so it is refused", name)
		}
		if carriedOut.holdsPosts && action.Effect != control.Changes {
			t.Errorf("%s changes what posts are authorized under, but the table says that it only reads", name)
		}
		// TestTheLocksOfEachAction sees what an action waits for, but not who takes the mutex.
		if want := slices.Contains(underTheMutex, name); carriedOut.locked != want {
			t.Errorf("%s runs under the mutex: %v; want %v", name, carriedOut.locked, want)
		}
	}
	for _, name := range control.ActionNames() {
		if daemonActions[name].run == nil {
			t.Errorf("internal/control has %s, which the daemon does not carry out", name)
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

// siteWithSecrets is a site whose accounts and peer are all called sample. What is stored
// for each of their passwords is secret.
func siteWithSecrets(t *testing.T, secret string) *daemon {
	t.Helper()
	s := &daemon{site: t.TempDir(), spam: spamfilter.New(spamfilter.DefaultSettings()), storage: storage.Fixed(storage.Configuration{}, nil, nil),
		readers: reader.Accounts{"sample": {Username: "sample", Verifier: secret}}}
	s.admission = admission.New(admission.Options{Site: s.site, Storage: s.storage})
	s.spamRules = spamdesk.NewRuleBook(s.site, s.spam, &s.mu)
	s.admins.Publish(admins.Accounts{"sample": {Name: "sample", Access: admins.Full, Verifier: secret}})
	verifier, err := password.Hash(secret)
	if err != nil {
		t.Fatal(err)
	}
	if s.peers, err = peers.NewRegistry([]peers.Peer{{Name: "sample", Inbound: &peers.Inbound{Username: "in", Verifier: verifier},
		Outbound:        &peers.Outbound{Address: "news.example.net:563", Username: "out", Password: secret},
		ManagementUsers: []peers.ManagementUser{{Username: "sample", Verifier: verifier}}}}); err != nil {
		t.Fatal(err)
	}
	return s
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
	was, is := siteWithSecrets(t, "sample-secret-before"), siteWithSecrets(t, "sample-secret")
	seen, secret, changed := map[string]bool{}, map[string]bool{}, map[string]string{}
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
		ctx := control.CollectChange(t.Context(), req)
		if values := valuesOf[req.Action]; values != nil {
			control.NoteChange(ctx, req.Action, values(call{was, ctx, control.ByCommand, req}), values(call{is, ctx, control.ByCommand, req}))
		}
		s.enter(ctx, control.ByCommand, req, "", "")
		if entry := entered[len(entered)-1]; entry.Old != "" || entry.New != "" {
			changed[req.Action] = entry.Old + " -> " + entry.New
		}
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
	// The old and the new one of each site are at hand here, and only that they differ is entered.
	for action, want := range map[string]string{
		"admin.rotate": " -> password=changed", "user.rotate": " -> password=changed",
		"peer.user.rotate":  " -> web-password:sample=changed inbound-password=changed outbound-password=changed",
		"peer.outbound.set": " -> web-password:sample=changed inbound-password=changed outbound-password=changed",
	} {
		if changed[action] != want {
			t.Errorf("%s changed %q; want %q", action, changed[action], want)
		}
	}
	for _, entry := range entered {
		if text := fmt.Sprintf("%+v", entry); strings.Contains(text, "sample-secret") || strings.Contains(text, "$argon2") {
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
	for _, request := range []string{`{"action":"peer.inbound.remove","args":["b"]}`, `{"action":"peer.inbound.remove","args":["c"],"user":"ali\u001bce"}`} {
		if resp := ask(request); resp.Error == "" {
			t.Error("a peer that is not there was changed")
		}
	}
	cancel()
	if err := <-served; err != nil {
		t.Error(err)
	}
	if len(entered) != 2 || entered[0].By != "command" || entered[0].About[0] != "b" || entered[0].User != "" ||
		entered[1].By != "command" || entered[1].About[0] != "c" || entered[1].User != "alice" {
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
		{Time: at, By: "kris", Action: "config.set", About: []string{"disk.min-free"}, AboutCount: 1, Details: "value=1", New: "2 GiB"},
		{Time: at, Action: "login", About: []string{"zoe"}, AboutCount: 1, Service: "admin", Address: "192.0.2.1", Count: 3, Until: at.Add(time.Minute), Error: "refused"},
	}}
	want := "2026-12-30T14:03:05Z\tkris\tgroup.apply\tlocal.a, local.b and 3 more\tchanges=5\tdone\n" +
		"2026-12-30T14:03:05Z\tcommand\tgroup.remove\t" + `"a\x1b[2J"` + "\t-\tfailed: " + `"line 1\nline 2"` + "\n" +
		"2026-12-30T14:03:05Z\tcommand\treload\t-\t-\tdone\n" +
		"2026-12-30T14:03:05Z\tkris\tstorage.check\t-\t-\tstopped by zoe\n" +
		"2026-12-30T14:03:05Z\tkris\tconfig.set\tdisk.min-free\tvalue=1 new=\"2 GiB\"\tdone\n" +
		"2026-12-30T14:03:05Z\t-\tlogin\tzoe\tservice=admin address=192.0.2.1 count=3 until=2026-12-30T14:04:05Z\tfailed: refused\n"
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
		{"", "", "1", "kind", "logins"}, {"", "", "1", "before", "0"}, {"", "", "1", "before", "x"}} {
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
	for _, kind := range []metadata.JournalKind{metadata.OwnEntry, metadata.LoginEntry, metadata.FailedLoginEntry} {
		if err := store.AddJournalEntry(t.Context(), metadata.JournalEntry{Kind: kind, At: at.Add(time.Hour), Action: "login"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		options []string
		want    []int64
	}{
		{nil, []int64{5, 4, 3, 2, 1}}, // A stranger can cause the others.
		{[]string{"kind", "change"}, []int64{4, 3, 2, 1}},
		{[]string{"kind", "own"}, []int64{5}},
		{[]string{"kind", "login"}, []int64{6}},
		{[]string{"kind", "failed-login"}, []int64{7}},
		{[]string{"kind", "all"}, []int64{7, 6, 5, 4, 3, 2, 1}},
		{[]string{"action", "reload"}, []int64{4, 3, 1}},
		{[]string{"action", "reload", "before", "4"}, []int64{3, 1}},
		{[]string{"since", "2026-12-30T15:01:00+01:00", "until", "2026-12-30T14:03:00Z"}, []int64{3, 2}},
		{[]string{"since", "", "until", "", "before", "", "action", "", "kind", ""}, []int64{5, 4, 3, 2, 1}},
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
	for _, wrong := range []string{"--until=yesterday", "--kind=logins"} {
		root := command()
		root.SetOut(new(bytes.Buffer))
		root.SetErr(new(bytes.Buffer))
		root.SetArgs([]string{"--site", t.TempDir(), "admin", "log", wrong})
		if err := root.ExecuteContext(t.Context()); exitCode(err) != 2 {
			t.Errorf("%s: %v", wrong, err)
		}
	}
}
