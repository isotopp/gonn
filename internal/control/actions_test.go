package control_test

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// Every action says whether it changes something, and has a name for each of its
// arguments.
func TestEveryActionIsComplete(t *testing.T) {
	t.Parallel()
	for _, name := range control.ActionNames() {
		action, found := control.ActionOf(name)
		if !found || action.Effect != control.Reads && action.Effect != control.Changes && action.Effect != control.Checks {
			t.Errorf("%s does not say what it does to the site", name)
		}
		if action.Effect == control.Reads && action.Args != nil {
			t.Errorf("%s is not in the journal, so nobody sees the names of its arguments", name)
		}
		if action.Repeats && len(action.Args) == 0 {
			t.Errorf("%s repeats an argument that it does not have", name)
		}
		for _, arg := range action.Args {
			if arg.Name == "" {
				t.Errorf("%s has an argument without a name", name)
			}
		}
	}
	if _, found := control.ActionOf("nope"); found {
		t.Error("there is an action nope")
	}
}

// isSetting stands in for the settings table.
func isSetting(name string) bool {
	return slices.Contains([]string{"web.peers", "mail.password-file", "spam.body", "mail.server", "mail.from"}, name)
}

func TestDescribe(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		action  string
		args    []string
		about   []string
		details string
	}{
		{"reload", nil, nil, ""},
		{"storage.check", nil, nil, ""},
		{"config.set", []string{"mail.server", "mail.example:587"}, []string{"mail.server"}, "value=mail.example:587"},
		{"config.set", []string{"mail.from", "news@site.example"}, []string{"mail.from"}, "value=news@site.example"},
		{"mail.check", nil, nil, ""},
		{"mail.check", []string{"kris@example.net"}, nil, "to=kris@example.net"},
		{"config.set", []string{"web.peers", "true"}, []string{"web.peers"}, "value=true"},
		{"config.set", []string{"mail.password-file", "hunter2"}, []string{"mail.password-file"}, ""},
		{"config.set", []string{"mail.pasword", "hunter2"}, []string{"mail.pasword"}, ""},
		{"config.set", []string{"paths.peers", "hunter2"}, []string{"paths.peers"}, ""},
		{"spam.drop", []string{"config.set", "spam.bdy", "hunter2"}, []string{"spam.bdy"}, ""},
		{"group.add", []string{"local.a", "false"}, []string{"local.a"}, "moderated=false"},
		{"group.add", []string{"local.a", "true", "", "plain"}, []string{"local.a"}, "moderated=true submission=plain"},
		{"group.describe", []string{"local.a", ""}, []string{"local.a"}, `description=""`},
		{"group.describe", []string{"local.a", "a=\"b\"\nc"}, []string{"local.a"}, `description="a=\"b\"\nc"`},
		{"group.apply", []string{"# all\nadd local.a moderated About # it\n\nremove local.b\ndescribe local.a A\nadd\n"}, []string{"local.b", "local.a"}, "changes=4"},
		{"group.junk.add", []string{"alt.*", "!alt.good"}, []string{"alt.*", "!alt.good"}, ""},
		{"group.unknown.create", []string{"", "local.a moderated", "local.b"}, []string{"local.a", "local.b"}, "local.a=moderated"},
		{"group.unknown.junk", []string{"hierarchy", "local.a"}, []string{"local.a"}, "what=hierarchy"},
		{"controlmsg.apply-checkgroups", []string{"<cg@example.net>", "9000", "0", "1", "12", "42", "mark", `{"add":{"only":["local.a"]}}`}, []string{"<cg@example.net>"},
			"add=9000 remove=0 moderate=1 describe=12 left-out=42"},
		{"motd.set", []string{"hello\n"}, nil, `message="6 bytes"`},
		{"user.limit", []string{"alice", "", "0"}, []string{"alice"}, "moderated-posts=0"},
		{"admin.access", []string{"kris", "read-only"}, []string{"kris"}, "access=read-only"},
		{"peer.legacy.inbound.set", []string{"up", "from", "192.0.2.1", "from", "192.0.2.2"}, []string{"up"}, "from=192.0.2.1 from=192.0.2.2"},
		{"peer.inbound.set", []string{"up", "", "", "path-identity", ""}, []string{"up"}, `path-identity=""`},
		{"peer.outbound.set", []string{"down", "", "", "", "connections", "8"}, []string{"down"}, "connections=8"},
		{"peer.outbound.set", []string{"down", "news.example:563", "login", "", "paused", "true"}, []string{"down"}, "address=news.example:563 username=login paused=true"},
		{"peer.spam", []string{"up", "report"}, []string{"up"}, "spam-filter=report"},
		{"spam.rule.set", []string{"casino", "pattern=a=b c", "until="}, []string{"casino"}, `pattern="a=b c" until=""`},
		{"spam.drop", []string{"config.set", "spam.body", "drop"}, []string{"spam.body"}, "value=drop"},
		{"spam.drop", []string{"spam.rule.add", "casino", "action=drop"}, []string{"casino"}, "action=drop"},
		{"spam.drop", []string{"67108864", "config.set", "spam.body", "drop"}, []string{"spam.body"}, "value=drop"},
		{"spam.drop", []string{"any", "spam.rule.set", "casino", "action=drop"}, []string{"casino"}, "action=drop"},
		{"spam.drop", []string{"spam.drop", "admin.add", "kris", "full", "hunter2"}, nil, "agreed=spam.drop action=admin.add"},
		{"spam.drop", []string{"0", "spam.drop", "admin.add", "kris", "full", "hunter2"}, nil, "agreed=0 action=spam.drop"},
		{"spam.drop", []string{"0", "nothing", "hunter2"}, nil, "agreed=0 action=nothing"},
		{"spam.drop", []string{"0"}, nil, `arguments="1 that do not fit"`},
		{"group.remove", []string{"a", "b"}, nil, `arguments="2 that do not fit"`},
	} {
		got := control.Describe(control.Request{Action: test.action, Args: test.args}, "", isSetting)
		if want := (control.Description{About: test.about, Count: len(test.about), Details: test.details}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s %q: %+v; want %+v", test.action, test.args, got, want)
		}
	}
}

func TestDescribeNamesAnImportedKeyByItsFingerprint(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "pgpcontrol", "testdata", "de.asc"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := pgpcontrol.ParseKeyFile(data)
	if err != nil {
		t.Fatal(err)
	}
	got := control.Describe(control.Request{Action: "controlkey.import", Args: []string{base64.StdEncoding.EncodeToString(data), "de.*"}}, "", isSetting)
	if len(got.About) != 1 || got.About[0] != key.Fingerprint || got.Details != "patterns=de.*" {
		t.Errorf("%+v; want the key %s", got, key.Fingerprint)
	}
}

// These are all the actions with a password, wherever it is. The table in the code
// is not asked, since it could be wrong.
func TestASecretIsNeverDescribed(t *testing.T) {
	t.Parallel()
	const secret = "s3cret \"wörd\"\\"
	for _, req := range []control.Request{
		{Action: "peer.inbound.set", Args: []string{"up", "login", secret}},
		{Action: "peer.inbound.set", Args: []string{"up", "login", secret, "path-identity", "news.example"}},
		{Action: "peer.outbound.set", Args: []string{"down", "news.example:563", "login", secret}},
		{Action: "peer.outbound.set", Args: []string{"down", "news.example:563", "login", secret, "tls-mode", "starttls", "connections", "4"}},
		{Action: "peer.outbound.set", Args: []string{"down", "", "", secret, "tls-name", "", "paused", "true"}},
		{Action: "peer.inbound.set", Args: []string{"up", "", secret}},
		{Action: "peer.user.add", Args: []string{"up", "login", secret}},
		{Action: "peer.user.rotate", Args: []string{"up", "login", secret}},
		{Action: "user.add", Args: []string{"alice", "local.*", secret}},
		{Action: "user.add", Args: []string{"alice", "local.*", "local.mod", secret}},
		{Action: "user.rotate", Args: []string{"alice", secret}},
		{Action: "admin.add", Args: []string{"kris", "full", secret}},
		{Action: "admin.rotate", Args: []string{"kris", secret}},
		{Action: "config.set", Args: []string{"mail.password", secret}},
		{Action: "config.set", Args: []string{"mail.pasword", secret}},
		{Action: "config.set", Args: []string{"mail.server", "news:" + secret + "@mail.example"}},
		{Action: "config.set", Args: []string{"mail.server", "smtp://news:" + secret + "@mail.example:587"}},
		// Nobody sends these, but then any argument can be the password.
		{Action: "peer.inbound.set", Args: []string{"up", secret}},
		{Action: "peer.inbound.set", Args: []string{"up", "login", "other", secret, "path-identity"}},
		{Action: "peer.outbound.set", Args: []string{"down", "news.example:563", "login", "", secret, "x"}},
		{Action: "user.rotate", Args: []string{"alice", "x", secret}},
		{Action: "admin.add", Args: []string{"kris", secret}},
	} {
		for _, form := range []string{"%s", "%q", "%+q", "%#v"} {
			quoted := secret
			if req.Action == "config.set" {
				quoted = req.Args[1]
			}
			failure := fmt.Sprintf("refused: "+form+" is no good", quoted)
			got := control.Describe(req, failure, isSetting)
			if text := fmt.Sprintf("%v", got); strings.Contains(text, "s3cret") || got.Error != control.HiddenError {
				t.Errorf("%s %q, %s: %+v", req.Action, req.Args, failure, got)
			}
		}
		if got := control.Describe(req, "the disk is full", isSetting); got.Error != "the disk is full" {
			t.Errorf("%s: an error without the secret became %q", req.Action, got.Error)
		}
	}
	// An empty password is in every text.
	if got := control.Describe(control.Request{Action: "user.rotate", Args: []string{"alice", ""}}, "no password", isSetting); got.Error != "no password" {
		t.Errorf("%+v", got)
	}
}

// An action can name things that its arguments do not have, since only it knows them.
func TestDescribeHasWhatTheActionNames(t *testing.T) {
	t.Parallel()
	ctx, named := control.CollectThings(t.Context())
	control.NameThings(ctx, []string{"local.gone", "local.new"})
	control.NameThings(t.Context(), []string{"nobody asked"})
	got := control.Describe(control.Request{Action: "controlmsg.approve", Args: []string{"<a@b>"}}, "", isSetting, *named...)
	if want := []string{"<a@b>", "local.gone", "local.new"}; !reflect.DeepEqual(got.About, want) || got.Count != 3 {
		t.Errorf("%+v; want %q", got, want)
	}
}

func TestDescribeCutsLongInput(t *testing.T) {
	t.Parallel()
	var lines strings.Builder
	for i := range 250 {
		fmt.Fprintf(&lines, "add local.g%03d\n", i)
	}
	lines.WriteString("remove local.gone\n")
	got := control.Describe(control.Request{Action: "group.apply", Args: []string{lines.String()}}, "", isSetting)
	if len(got.About) != control.MaxThings || got.About[0] != "local.gone" || got.About[19] != "local.g018" || got.Count != 251 || got.Details != "changes=251" {
		t.Errorf("%+v", got)
	}
	long := strings.Repeat("ü", control.MaxText)
	got = control.Describe(control.Request{Action: "group.describe", Args: []string{long, long}}, long, isSetting)
	for _, text := range []string{got.About[0], got.Details, got.Error} {
		if len(text) > control.MaxText || len(text) < control.MaxText-8 || !utf8.ValidString(text) || !strings.HasSuffix(text, "…") {
			t.Errorf("%d bytes, ending in %q", len(text), text[len(text)-8:])
		}
	}
	got = control.Describe(control.Request{Action: "group.junk.add", Args: []string{"first", long, "b"}}, "", isSetting)
	if len(got.About) != 1 || got.Count != 3 {
		t.Errorf("%d things of %d, although they are longer than the limit together", len(got.About), got.Count)
	}
}
