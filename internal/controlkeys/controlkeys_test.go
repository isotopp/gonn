package controlkeys

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"gonn/internal/checkgroups"
	"gonn/internal/pgpcontrol"
)

// The fingerprints as the hierarchies publish them, looked up on 2026-12-29:
//
//   - Big 8: INN's samples/control.ctl of 2026-12-03 has the fingerprint, and so
//     has ftp.isc.org/pub/usenet/CONFIG/control.ctl. The board's page "How to
//     Use Checkgroups and Control Messages" at www.big-8.org quotes it too, and
//     names the key ID FAFE7B550C18C8B7 as the one since 2021-06-28.
//   - de.*: www.dana.de/mod/tech-info.html, and both files of the ISC and INN.
//
// Looked up on 2026-12-30 in the PGPKEYS of the ISC: at.*, fido7.*, fr.*, nl.* and
// us.*. INN's control.ctl has the same for the last three, and none for at.* and
// fido7.*.
const (
	big8Key = "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7"
	deKey   = "5BB05288BF55194F667DC2AE16262825"

	big8Pattern = "comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*"
)

func TestDefaultKeysAreThePublishedOnes(t *testing.T) {
	t.Parallel()
	site := t.TempDir()
	set, done, err := Set{}.InstallDefaults(site)
	if err != nil {
		t.Fatal(err)
	}
	want := "45200BD5A121EA7CEFB2956C25754D27\toff\tnl.*\tRSA 1024\t1997-01-08\tnl.newsgroups\n" +
		"55A1EAA843E0E904FBE50572003A99CC\toff\tat.*\tRSA 1024\t1997-04-10\taustrian usenet coordinator <control@usenet.backbone.at>\n" +
		deKey + "\ton\tde.*\tRSA 1024\t1996-05-18\tde.admin.news.announce, <moderator@dana.de>\n" +
		big8Key + "\ton\t" + big8Pattern + "\tRSA 4096\t2021-03-14\tnews.announce.newgroups\n" +
		"BB96EB2CCFD075C8E9DEC2C21DA29D87B73CAF1B\toff\tus.*\tDSA 1024\t2008-08-29\tus-control@lists.killfile.org\n" +
		"D5F369B297573622015354E7FA423E89970EB10B\toff\tfr.*\tRSA 4096\t2020-11-20\tcontrol@usenet-fr.news.eu.org\n" +
		"D854B71EEBEA7CDE12247CE1D9F1B12C\toff\tfido7.*\tRSA 1024\t1996-07-15\tfido7.announce.newgroups\n"
	if got := set.List().Text(); got != want {
		t.Errorf("the default keys are\n%swant\n%s", got, want)
	}
	if len(done) != 7 || slices.ContainsFunc(done, func(key Default) bool { return !key.Installed }) {
		t.Errorf("reported %+v", done)
	}
	if files, err := keyFiles.ReadDir("keys"); err != nil || len(files) != len(done) {
		t.Errorf("%d files, %v; want one for each key", len(files), err)
	}
	if loaded := load(t, site); loaded.List().Text() != want {
		t.Errorf("loaded again they are\n%s", loaded.List().Text())
	}
	for _, name := range []string{KeyringFile, SettingsFile} {
		if info, err := os.Stat(filepath.Join(site, name)); err != nil || info.Mode() != 0o600 {
			t.Errorf("%s: %v, %v; want mode 0600", name, info, err)
		}
	}
	const file = `  # de.admin.news.announce, <moderator@dana.de>
  5BB05288BF55194F667DC2AE16262825:
    pattern: de.*
    enabled: true
  # news.announce.newgroups
  8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7:
    pattern: comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*
    enabled: true
  # us-control@lists.killfile.org
  BB96EB2CCFD075C8E9DEC2C21DA29D87B73CAF1B:
    pattern: us.*
    enabled: false
`
	if got := read(t, site, SettingsFile); !strings.HasPrefix(got, "keys:\n  # nl.newsgroups\n") || !strings.Contains(got, file) {
		t.Errorf("%s:\n%s", SettingsFile, got)
	}
}

func load(t *testing.T, site string) Set {
	t.Helper()
	set, err := Load(site)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func read(t *testing.T, site, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(site, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, site, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(site, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// newSite returns a site directory with the two default keys that are on.
func newSite(t *testing.T) (string, Set) {
	t.Helper()
	site := t.TempDir()
	set, _, err := Set{}.Import(site, publicKey(t, "keys/de.asc"), "de.*", "")
	if err == nil {
		set, _, err = set.Import(site, publicKey(t, "keys/big8.asc"), big8Pattern, "")
	}
	if err != nil {
		t.Fatal(err)
	}
	return site, set
}

func publicKey(t *testing.T, file string) pgpcontrol.Key {
	t.Helper()
	data, err := keyFiles.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	key, err := pgpcontrol.ParseKeyFile(data)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestDefaultsLeaveTheKeysOfTheSite(t *testing.T) {
	t.Parallel()
	site := t.TempDir()
	set, _, err := Set{}.Import(site, publicKey(t, "keys/de.asc"), "de.comp.*", "")
	if err != nil {
		t.Fatal(err)
	}
	if set, _, err = set.SetEnabled(site, deKey, false); err != nil {
		t.Fatal(err)
	}
	set, done, err := set.InstallDefaults(site)
	if err != nil || len(done) != 7 || !done[0].Installed || done[1].Installed || done[1].Pattern != "de.comp.*" || done[1].Enabled {
		t.Fatalf("reported %+v, %v", done, err)
	}
	for _, set := range []Set{set, load(t, site)} {
		if de := set.keys[deKey]; de.Pattern != "de.comp.*" || de.Enabled || len(set.keys) != 7 {
			t.Errorf("the keys are\n%s", set.List().Text())
		}
	}
	before := read(t, site, SettingsFile)
	if _, done, err = set.InstallDefaults(site); err != nil || slices.ContainsFunc(done, func(key Default) bool { return key.Installed }) || read(t, site, SettingsFile) != before {
		t.Errorf("a second time: %+v, %v", done, err)
	}
}

func TestChanges(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	step := func(what, want string) func(Set, Key, error) {
		return func(next Set, key Key, err error) {
			t.Helper()
			if err != nil || key.String() != want {
				t.Fatalf("%s: %s, %v; want %s", what, key, err, want)
			}
			set = next
			if got := load(t, site).List().Text(); got != set.List().Text() {
				t.Fatalf("%s: the files have\n%sthe set\n%s", what, got, set.List().Text())
			}
		}
	}
	const de = deKey + " (de.admin.news.announce, <moderator@dana.de>) for "
	before := set
	step("pattern", de+"de.comp.*,!de.comp.lang.*, on")(set.SetPattern(site, "D3033C99", " de.comp.* , !de.comp.lang.*"))
	step("off", de+"de.comp.*,!de.comp.lang.*, off")(set.SetEnabled(site, deKey, false))
	step("on", de+"de.comp.*,!de.comp.lang.*, on")(set.SetEnabled(site, "0x5bb05288", true))
	if key := before.keys[deKey]; key.Pattern != "de.*" {
		t.Errorf("the set before the changes has the pattern %s", key.Pattern)
	}
	// A comment of the operator stays.
	write(t, site, SettingsFile, strings.Replace(read(t, site, SettingsFile), "pattern: de.comp", "# only computers\n    pattern: de.comp", 1))
	step("remove", big8Key+" (news.announce.newgroups) for "+big8Pattern+", on")(set.Remove(site, "8E18 1BEF 0BE6 3896 2C1A  5C98 FAFE 7B55 0C18 C8B7"))
	if text := read(t, site, SettingsFile); !strings.Contains(text, "# only computers") || strings.Contains(text, "newgroups") {
		t.Errorf("%s after the removal:\n%s", SettingsFile, text)
	}
	if ring := read(t, site, KeyringFile); ring != string(publicKey(t, "keys/de.asc").Data) {
		t.Error("the keyring still has the removed key")
	}
	step("remove the last", de+"de.comp.*,!de.comp.lang.*, on")(set.Remove(site, deKey))
	if got := set.List().Text(); !strings.HasPrefix(got, "no keys; ") {
		t.Errorf("list without keys: %q", got)
	}
	step("import", big8Key+" (news.announce.newgroups) for news.*, on")(set.Import(site, publicKey(t, "keys/big8.asc"), "news.*", ""))
	step("import another", de+"de.*, on")(set.Import(site, publicKey(t, "keys/de.asc"), "de.*", ""))
	if text := read(t, site, SettingsFile); strings.Count(text, "\n  # de.admin.news.announce, <moderator@dana.de>\n  "+deKey+":\n    pattern: de.*\n") != 1 {
		t.Errorf("an added key has no comment with its user IDs:\n%s", text)
	}
	if _, _, err := set.Import(site, publicKey(t, "keys/big8.asc"), "comp.*", ""); err == nil || !strings.Contains(err.Error(), "there already: "+big8Key) {
		t.Errorf("import again: %v", err)
	}
	if set.keys[big8Key].Pattern != "news.*" {
		t.Error("a refused import changed the pattern")
	}
}

func TestPatterns(t *testing.T) {
	t.Parallel()
	for pattern, want := range map[string]string{
		"de.*": "", "comp.*, misc.*": "", "de.*,!de.alt.*": "", "local.announce": "",
		"":           "selects no group",
		"  ":         "selects no group",
		"de.*,":      "invalid group pattern",
		"!de.*":      "selects no group",
		"*":          "all groups",
		"de.*, *":    "all groups",
		"!*,de.*":    "all groups",
		"comp*":      "invalid group pattern",
		"de.*\nx":    "invalid group pattern",
		"de.*|rec.*": "invalid group pattern",
	} {
		err := CheckPattern(pattern)
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v; want %q", pattern, err, want)
		}
	}
}

func TestFind(t *testing.T) {
	t.Parallel()
	list := List{Keys: []Info{
		{Fingerprint: "1111111122222222333333334444444455555555", KeyID: "4444444455555555"},
		{Fingerprint: "1111111199999999333333334444444466666666", KeyID: "4444444466666666"},
		{Fingerprint: "55555555AAAAAAAABBBBBBBBCCCCCCCC", KeyID: "DDDDDDDD77777777"},
	}}
	for name, want := range map[string]string{
		"1111111122222222333333334444444455555555": "1111111122222222",
		"11111111 2222":    "1111111122222222",
		"0x66666666":       "1111111199999999",
		"77777777":         "55555555AAAAAAAA",
		"dddddddd77777777": "55555555AAAAAAAA",
		"bbbbcccccccc":     "55555555AAAAAAAA",
		"11111111":         "!several keys",
		"55555555":         "!several keys",
		"5555555":          "!names no key",
		"":                 "!names no key",
		"news.announce":    "!names no key",
		"3333333344444444": "!no key 3333333344444444",
		"11111111222222223333333344444444555555550": "!no key",
	} {
		got, err := list.Find(name)
		if refused, no := strings.CutPrefix(want, "!"); no {
			if err == nil || !strings.Contains(err.Error(), refused) {
				t.Errorf("%q: %s, %v; want %q", name, got.Fingerprint, err, refused)
			}
		} else if err != nil || !strings.HasPrefix(got.Fingerprint, want) {
			t.Errorf("%q: %s, %v; want %s", name, got.Fingerprint, err, want)
		}
	}
}

func TestLoadRefusesBrokenFiles(t *testing.T) {
	t.Parallel()
	good, _ := newSite(t)
	settings, ring := read(t, good, SettingsFile), read(t, good, KeyringFile)
	for _, test := range []struct{ name, settings, ring, want string }{
		{"empty settings", "", ring, SettingsFile + " is empty"},
		{"no YAML", "keys: [", ring, SettingsFile},
		{"unknown word", strings.Replace(settings, "enabled:", "enable:", 1), ring, "field enable not found"},
		{"no state", strings.Replace(settings, "    enabled: true\n", "", 1), ring, deKey + " needs enabled"},
		{"no pattern", strings.Replace(settings, "    pattern: de.*\n", "", 1), ring, deKey + `: the pattern "" selects no group`},
		{"bad pattern", strings.Replace(settings, "de.*\n", "de*\n", 1), ring, deKey + `: invalid group pattern "de*"`},
		{"unknown key", strings.Replace(settings, deKey, "D3033C99", 1), ring, `key "D3033C99" is not in ` + KeyringFile},
		{"empty keyring", settings, "", "is not in " + KeyringFile},
		{"damaged keyring", settings, ring[:len(ring)-1], KeyringFile + " cannot be read"},
		{"armored keyring", settings, "-----BEGIN PGP PUBLIC KEY BLOCK-----\n", KeyringFile + " cannot be read"},
		{"key twice", settings, ring + ring, "twice"},
	} {
		site := t.TempDir()
		write(t, site, SettingsFile, test.settings)
		write(t, site, KeyringFile, test.ring)
		if set, err := Load(site); err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), site) || len(set.keys) != 0 {
			t.Errorf("%s: %v; want %q", test.name, err, test.want)
		}
	}
	site := t.TempDir()
	write(t, site, SettingsFile, settings)
	if _, err := Load(site); err == nil || !strings.Contains(err.Error(), "is not in "+KeyringFile) {
		t.Errorf("without a keyring: %v", err)
	}
	// A key without settings, as after a stop between the two files, or when
	// the operator has deleted the entry, does not count.
	site = t.TempDir()
	write(t, site, KeyringFile, ring)
	if set := load(t, site); len(set.keys) != 0 {
		t.Errorf("without settings:\n%s", set.List().Text())
	}
	write(t, site, SettingsFile, "keys: {}\n")
	if set := load(t, site); len(set.keys) != 0 {
		t.Errorf("with no settings for any key:\n%s", set.List().Text())
	}
	if set := load(t, t.TempDir()); len(set.keys) != 0 {
		t.Error("an old site has keys")
	}
}

// YAML would read these fingerprints as numbers.
func TestFingerprintsStayText(t *testing.T) {
	t.Parallel()
	site := t.TempDir()
	set := Set{keys: map[string]Key{}}
	want := []string{"12345678901234567890123456789012", "1234567890123456789012345678E012"}
	for _, fingerprint := range want {
		set.keys[fingerprint] = Key{Key: pgpcontrol.Key{Fingerprint: fingerprint, UserIDs: []string{"x"}}, Pattern: "de.*"}
	}
	for range 2 { // The second time, the entries are merged into the file.
		if err := set.saveSettings(site); err != nil {
			t.Fatal(err)
		}
		var file settings
		if err := yaml.Unmarshal([]byte(read(t, site, SettingsFile)), &file); err != nil {
			t.Fatal(err)
		}
		if got := slices.Sorted(maps.Keys(file.Keys)); !slices.Equal(got, want) {
			t.Errorf("read again: %q", got)
		}
	}
}

// A change that cannot be saved changes nothing.
func TestAFailedSaveKeepsTheKeys(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	// A directory in the place of the file makes the rename fail.
	block := func(name string) {
		t.Helper()
		path := filepath.Join(site, name)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// A keyring that is too large is not written.
	if err := os.Remove(filepath.Join(site, KeyringFile)); err != nil {
		t.Fatal(err)
	}
	large := set.keys[big8Key]
	large.Data = make([]byte, pgpcontrol.MaxKeyringBytes+1)
	next, _, err := set.with(large).Remove(site, deKey)
	if err == nil || !strings.Contains(err.Error(), "still in the keyring") || len(next.keys) != 1 {
		t.Errorf("remove without the keyring: %v\n%s", err, next.List().Text())
	}
	if next, _, err = next.Import(site, publicKey(t, "keys/de.asc"), "de.*", ""); err == nil || len(next.keys) != 1 {
		t.Errorf("import without the keyring: %v", err)
	}
	block(SettingsFile)
	for what, change := range map[string]func() (Set, Key, error){
		"pattern": func() (Set, Key, error) { return set.SetPattern(site, deKey, "de.alt.*") },
		"disable": func() (Set, Key, error) { return set.SetEnabled(site, deKey, false) },
		"remove":  func() (Set, Key, error) { return set.Remove(site, deKey) },
	} {
		if next, _, err := change(); err == nil || next.List().Text() != set.List().Text() {
			t.Errorf("%s: %v\n%s", what, err, next.List().Text())
		}
	}
}

// The keyring is checked as the settings are. A key without settings is none, and
// does not count as an edit.
func TestAKeyringThatIsNotLoadedIsKept(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	without, _, err := set.Remove(site, deKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := set.saveKeyring(site); err != nil { // With the removed key.
		t.Fatal(err)
	}
	if without, _, err = without.SetPattern(site, big8Key, "comp.*"); err != nil {
		t.Errorf("a key without settings: %v", err)
	}
	if err := os.WriteFile(filepath.Join(site, KeyringFile), set.keys[deKey].Data, 0o600); err != nil {
		t.Fatal(err)
	}
	ring := read(t, site, KeyringFile)
	if _, _, err := without.InstallDefaults(site); err == nil || !strings.Contains(err.Error(), KeyringFile+" has changes that are not loaded yet") {
		t.Errorf("an edited keyring: %v", err)
	}
	if read(t, site, KeyringFile) != ring {
		t.Error("the keyring was written")
	}
}

// TestMain makes the test binary a stand-in for gpg when it is run like one:
// it answers a check with the file status in its directory. It is no script,
// since Linux refuses to run a file that a program started at the same time
// still has open.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--homedir" {
		if slices.Contains(os.Args, "--version") {
			fmt.Println("gpg (GnuPG) 1.4.23")
		} else {
			status, _ := os.ReadFile(filepath.Join(filepath.Dir(os.Args[0]), "status"))
			fmt.Print(string(status))
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// standIn returns a stand-in that gives status as its answer to a check.
func standIn(t *testing.T, status string) pgpcontrol.Program {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "gpg")
	if err := os.Symlink(self, path); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "status", status)
	return pgpcontrol.Program{Path: path}
}

func signedBy(fingerprint string) string {
	return "[GNUPG:] GOODSIG 1 x\n[GNUPG:] VALIDSIG " + fingerprint + " 2026-06-18 1781760789 0 3 0 1 1 01 " + fingerprint + "\n"
}

func message(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "pgpcontrol", "testdata", name+".article"))
	if err != nil {
		t.Fatal(err)
	}
	return bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
}

func scope(t *testing.T, text string) checkgroups.Scope {
	t.Helper()
	scope, err := checkgroups.ParseScope(text)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

func TestVerdict(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	off, _, err := set.SetEnabled(site, deKey, false)
	if err != nil {
		t.Fatal(err)
	}
	other, set := newSite(t)
	narrow, _, err := set.SetPattern(other, deKey, "de.comp.*")
	if err != nil {
		t.Fatal(err)
	}
	none, _, err := off.Remove(site, deKey)
	if err != nil {
		t.Fatal(err)
	}
	de := pgpcontrol.Result{Outcome: pgpcontrol.Good, Fingerprint: deKey, SignedAt: time.Unix(1781760789, 0)}
	bad := pgpcontrol.Result{Outcome: pgpcontrol.Bad, Reason: "the signature does not fit the article"}
	one := func(names ...string) Names { return Names{Groups: names} }
	for _, test := range []struct {
		name    string
		result  pgpcontrol.Result
		keys    Set
		names   Names
		outcome pgpcontrol.Outcome
		covers  bool
		genuine bool
		reason  string
	}{
		{"newgroup", de, set, one("de.comp.test"), pgpcontrol.Good, true, true, ""},
		{"another hierarchy", de, set, one("comp.test"), pgpcontrol.Good, false, false, "only for de.*"},
		{"one of several names", de, set, one("de.test", "comp.test"), pgpcontrol.Good, false, false, "only for"},
		{"no names", de, set, one(), pgpcontrol.Good, false, false, "only for"},
		{"checkgroups", de, set, Names{[]string{"de.test"}, scope(t, "de")}, pgpcontrol.Good, true, true, ""},
		{"checkgroups that lists nothing", de, set, Names{nil, scope(t, "de")}, pgpcontrol.Good, true, true, ""},
		// It names only groups of de.*, but would remove all of comp.*.
		{"checkgroups of a wider scope", de, set, Names{[]string{"de.test"}, scope(t, "de comp")}, pgpcontrol.Good, false, false, "only for"},
		{"checkgroups with a foreign group", de, set, Names{[]string{"comp.test"}, scope(t, "de")}, pgpcontrol.Good, false, false, "only for"},
		{"narrowed, inside", de, narrow, one("de.comp.test"), pgpcontrol.Good, true, true, ""},
		{"narrowed, checkgroups", de, narrow, Names{[]string{"de.comp.test"}, scope(t, "de")}, pgpcontrol.Good, false, false, "only for de.comp.*"},
		{"switched off", de, off, one("de.test"), pgpcontrol.Good, true, false, "switched off"},
		{"no settings", de, none, one("de.test"), pgpcontrol.UnknownKey, false, false, "has no settings"},
		{"bad", bad, set, one("de.test"), pgpcontrol.Bad, false, false, "does not fit"},
	} {
		got := test.keys.judge(test.result, test.names)
		if got.Outcome != test.outcome || got.Covers != test.covers || got.Genuine() != test.genuine ||
			!strings.Contains(got.Reason, test.reason) || (got.Reason == "") != (test.reason == "") {
			t.Errorf("%s: %s, covers %v, genuine %v, %q", test.name, got.Outcome, got.Covers, got.Genuine(), got.Reason)
		}
		if good := test.outcome == pgpcontrol.Good; good != (got.Fingerprint == deKey) || good != (got.Key.Fingerprint == deKey) || good == got.SignedAt.IsZero() {
			t.Errorf("%s: signed by %q, key %q, at %s", test.name, got.Fingerprint, got.Key.Fingerprint, got.SignedAt)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	article, names := message(t, "de-newgroup"), Names{Groups: []string{"de.test"}}
	checker := Checker{Program: standIn(t, signedBy(deKey)), Site: site, Keys: set}
	if got := checker.Check(t.Context(), article, names); !got.Genuine() || got.Key.Fingerprint != deKey {
		t.Errorf("a good message: %+v", got.Result)
	}
	checker.Program = pgpcontrol.Program{}
	if got := checker.Check(t.Context(), article, names); got.Genuine() || got.Outcome != pgpcontrol.Unchecked {
		t.Errorf("without a program: %+v", got.Result)
	}
	if got := checker.Check(t.Context(), []byte("Subject: x\r\n\r\nx\r\n"), names); got.Outcome != pgpcontrol.Unsigned {
		t.Errorf("an unsigned article without a program: %+v", got.Result)
	}
}

// A message that was genuine is judged by the keys of the checker that is asked
// again, without the program.
func TestAgain(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	off, _, err := set.SetEnabled(site, deKey, false)
	if err != nil {
		t.Fatal(err)
	}
	other, set := newSite(t)
	narrow, _, err := set.SetPattern(other, deKey, "de.comp.*")
	if err != nil {
		t.Fatal(err)
	}
	names := Names{Groups: []string{"de.test"}}
	signed := time.Unix(1781760789, 0)
	first := set.judge(pgpcontrol.Result{Outcome: pgpcontrol.Good, Fingerprint: deKey, SignedAt: signed}, names)
	program := pgpcontrol.Program{Path: "/nowhere/gpg1"}
	for _, test := range []struct {
		checker Checker
		verdict Verdict
		want    State
	}{
		{Checker{Program: program, Keys: set}, first, GoodSignature},
		{Checker{Program: program, Keys: off}, first, KeySwitchedOff},
		{Checker{Program: program, Keys: narrow}, first, WrongHierarchy},
		{Checker{Program: program}, first, UnknownKey},
		{Checker{Keys: set}, first, CannotBeChecked},
		{Checker{Program: program, Keys: set}, off.judge(first.Result, names), GoodSignature},
		{Checker{Program: program, Keys: set}, Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Bad}}, BadSignature},
	} {
		got := test.checker.Again(test.verdict, names)
		if got.State() != test.want || (got.Reason == "") != (test.want == GoodSignature || test.want == BadSignature) {
			t.Errorf("%q, reason %q; want %q", got.State(), got.Reason, test.want)
		}
		if got.Outcome == pgpcontrol.Good && !got.SignedAt.Equal(signed) {
			t.Errorf("%q: signed at %s", got.State(), got.SignedAt)
		}
	}
}

// A message can be genuine only if one key that is on is good for all of it.
func TestCanCover(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	off, _, err := set.SetEnabled(site, deKey, false)
	if err != nil {
		t.Fatal(err)
	}
	de, err := checkgroups.ParseScope("de")
	if err != nil {
		t.Fatal(err)
	}
	program := pgpcontrol.Program{Path: "/nowhere/gpg1"}
	for _, test := range []struct {
		checker Checker
		names   Names
		want    bool
	}{
		{Checker{Program: program, Keys: set}, Names{Groups: []string{"de.test"}}, true},
		{Checker{Program: program, Keys: set}, Names{Groups: []string{"de.test"}, Scope: de}, true},
		{Checker{Program: program, Keys: set}, Names{Groups: []string{"de.test", "alt.test"}}, false},
		{Checker{Program: program, Keys: set}, Names{Groups: []string{"alt.test"}}, false},
		{Checker{Program: program, Keys: set}, Names{}, false},
		{Checker{Program: program, Keys: off}, Names{Groups: []string{"de.test"}}, false},
		{Checker{Program: program}, Names{Groups: []string{"de.test"}}, false},
		{Checker{Keys: set}, Names{Groups: []string{"de.test"}}, false},
	} {
		if got := test.checker.CanCover(test.names); got != test.want {
			t.Errorf("%+v with %d keys, program %q: %v", test.names, len(test.checker.Keys.keys), test.checker.Program.Path, got)
		}
	}
}

func TestPatternFor(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	off, _, err := set.SetEnabled(site, deKey, false)
	if err != nil {
		t.Fatal(err)
	}
	pattern, on := set.PatternFor("de.test")
	if want := set.keys[deKey].Pattern; !on || pattern != want {
		t.Errorf("%q, %v; want %q", pattern, on, want)
	}
	for _, keys := range []Set{off, {}} {
		if pattern, on := keys.PatternFor("de.test"); on {
			t.Errorf("a key that is not on gives %q", pattern)
		}
	}
	if pattern, on := set.PatternFor("alt.test"); on {
		t.Errorf("alt.test has the key for %q", pattern)
	}
}

// A signature by a key that the site does not have, and what is wrong with an
// article itself, show without the program. The others need it, also if the key
// is off, for the list says so only of a good signature.
func TestLook(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	off, _, err := set.SetEnabled(site, deKey, false)
	if err != nil {
		t.Fatal(err)
	}
	subkey, _, err := set.Import(t.TempDir(), madeKey(t, "subkey-expired.gpg"), "example.*", "")
	if err != nil {
		t.Fatal(err)
	}
	damaged := bytes.Replace(message(t, "de-newgroup"), []byte("n6Gfi"), []byte("n6Gfj"), 1)
	for _, test := range []struct {
		name    string
		keys    Set
		article []byte
		final   bool
		want    State
	}{
		{"known key", set, message(t, "de-newgroup"), false, ""},
		{"key that is off", off, message(t, "de-newgroup"), false, ""},
		{"subkey", subkey, message(t, "made/subkey"), false, ""},
		{"unknown subkey", set, message(t, "made/subkey"), true, UnknownKey},
		{"unknown key", set, message(t, "big8-newgroup-old-key"), true, UnknownKey},
		{"no keys", Set{}, message(t, "de-newgroup"), true, UnknownKey},
		{"damaged", set, damaged, true, BadSignature},
		{"unsigned", set, []byte("Subject: x\r\n\r\nx\r\n"), true, Unsigned},
	} {
		got, final := (Checker{Keys: test.keys}).Look(test.article)
		if final != test.final || final && got.State() != test.want || got.Genuine() {
			t.Errorf("%s: %+v, final %v", test.name, got.Result, final)
		}
	}
}

// madeKey is one of the keys that were made for the tests of pgpcontrol.
func madeKey(t *testing.T, file string) pgpcontrol.Key {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "pgpcontrol", "testdata", "made", file))
	if err != nil {
		t.Fatal(err)
	}
	key, err := pgpcontrol.ParseKeyFile(data)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// The list says of a key that it is revoked or expired after the fields that it
// always has.
func TestListSaysWhichKeysAreRevoked(t *testing.T) {
	t.Parallel()
	now := time.Now()
	_, set := newSite(t)
	plain := set.List()
	if text := plain.At(now, KeyStates{deKey: {Expires: now.Add(time.Hour)}}).Text(); text != plain.Text() {
		t.Errorf("with a key that has not ended yet:\n%s", text)
	}
	list := plain.At(now, KeyStates{deKey: {Expires: now.Add(-time.Hour)}, big8Key: {Revoked: true, Expires: now.Add(-time.Hour)}})
	lines, before := strings.Split(list.Text(), "\n"), strings.Split(plain.Text(), "\n")
	if lines[0] != before[0]+"\texpired" || lines[1] != before[1]+"\trevoked" {
		t.Errorf("list:\n%s", list.Text())
	}
	if data, err := json.Marshal(list.Keys[1]); err != nil || !strings.HasSuffix(string(data), `,"validity":"revoked"}`) {
		t.Errorf("JSON %s, %v", data, err)
	}
	if data, _ := json.Marshal(plain.Keys[1]); strings.Contains(string(data), "validity") {
		t.Errorf("JSON %s", data)
	}
}

func TestReady(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	program := standIn(t, "")
	if version, err := (Checker{Program: program, Site: site, Keys: set}).Ready(t.Context()); err != nil || version != "1.4.23" {
		t.Errorf("ready: %q, %v", version, err)
	}
	off := set
	for _, fingerprint := range []string{deKey, big8Key} {
		var err error
		if off, _, err = off.SetEnabled(site, fingerprint, false); err != nil {
			t.Fatal(err)
		}
	}
	for want, checker := range map[string]Checker{
		"switched off":              {Site: site, Keys: set},
		"no key is switched on":     {Program: program, Site: site},
		"no key is switched on\x00": {Program: program, Site: site, Keys: off},
		"not found":                 {Program: pgpcontrol.Program{Path: "gonn-has-no-such-gpg"}, Site: site, Keys: set},
	} {
		if _, err := checker.Ready(t.Context()); err == nil || !strings.Contains(err.Error(), strings.TrimSuffix(want, "\x00")) {
			t.Errorf("%v; want %q", err, want)
		}
	}
}

// The keyring that a new site gets does its job with the real program, which
// had no part in making it.
func TestRealProgram(t *testing.T) {
	t.Parallel()
	path := os.Getenv("GONN_TEST_GPG1")
	if path == "" {
		var err error
		if path, err = exec.LookPath("gpg1"); err != nil {
			t.Skip("no gpg1 in PATH, and GONN_TEST_GPG1 is not set")
		}
	}
	site, set := newSite(t)
	checker := Checker{Program: pgpcontrol.Program{Path: path}, Site: site, Keys: set}
	if version, err := checker.Ready(t.Context()); err != nil {
		t.Fatalf("ready: %q, %v", version, err)
	}
	for _, test := range []struct {
		name    string
		names   Names
		key     string
		genuine bool
	}{
		{"big8-newgroup", Names{Groups: []string{"comp.lang.go"}}, big8Key, true},
		{"big8-newgroup-old-key", Names{Groups: []string{"comp.lang.go"}}, "", false},
		{"de-newgroup", Names{Groups: []string{"de.comp.hardware.massenspeicher"}}, deKey, true},
		{"de-rmgroup", Names{Groups: []string{"de.admin.net-abuse.announce"}}, deKey, true},
		{"de-checkgroups", Names{Scope: scope(t, "de")}, deKey, true},
		{"de-checkgroups", Names{Scope: scope(t, "de comp")}, deKey, false},
	} {
		got := checker.Check(t.Context(), message(t, test.name), test.names)
		t.Log(fmt.Sprintf("%-21s genuine %-5v %s, %s %s", test.name, got.Genuine(), got.Outcome, got.Fingerprint, got.Reason))
		if got.Fingerprint != test.key || got.Genuine() != test.genuine {
			t.Errorf("%s: %+v", test.name, got.Result)
		}
	}
	if states, err := checker.KeyStates(t.Context()); err != nil || len(states) < 2 || states[big8Key].Revoked {
		t.Errorf("states %+v, %v", states, err)
	}
	entries, err := os.ReadDir(site)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{KeyringFile, SettingsFile}) {
		t.Errorf("the checks left files: %q", names)
	}
}

// twin returns another key with the fingerprint of one in the format of PGP 2: the
// last byte of its modulus has become the first of its exponent.
func twin(t *testing.T, key pgpcontrol.Key) pgpcontrol.Key {
	t.Helper()
	// The header of three bytes, then version, time, days and algorithm. The modulus
	// has 1024 bits.
	const start, modulus = 3 + 8, 1024 / 8
	number := func(data []byte) []byte {
		size := len(data)*8 - bits.LeadingZeros8(data[0])
		return append([]byte{byte(size >> 8), byte(size)}, data...)
	}
	n := key.Data[start+2 : start+2+modulus]
	packet := int(key.Data[1])<<8 | int(key.Data[2])
	e := key.Data[start+2+modulus+2 : 3+packet]
	body := slices.Concat(key.Data[3:start], number(n[:modulus-1]), number(append([]byte{n[modulus-1]}, e...)))
	data := slices.Concat([]byte{key.Data[0], byte(len(body) >> 8), byte(len(body))}, body, key.Data[3+packet:])
	other, err := pgpcontrol.ParseKeyFile(data)
	if err != nil || other.Fingerprint != key.Fingerprint || other.Type == key.Type {
		t.Fatalf("no twin: %s, %s, %v", other.Fingerprint, other.Type, err)
	}
	return other
}

// What was shown is what is imported, or nothing.
func TestAnOfferIsForOneKeyAndItsGroups(t *testing.T) {
	t.Parallel()
	site := t.TempDir()
	de := publicKey(t, "keys/de.asc")
	set, _, err := Set{}.Import(site, publicKey(t, "keys/big8.asc"), big8Pattern, "")
	if err != nil {
		t.Fatal(err)
	}
	offer, err := set.Offer(de, "de.*, !de.example.*")
	if err != nil || offer.Key.Fingerprint != deKey || offer.Key.Pattern != "de.*,!de.example.*" || !offer.Key.Enabled {
		t.Fatalf("offered %+v, %v", offer, err)
	}
	named := de
	named.Data = slices.Concat(de.Data, []byte{0xb4, 1, 'x'}) // One more user ID.
	for name, other := range map[string]struct {
		key     pgpcontrol.Key
		pattern string
	}{
		"other groups":                    {de, "de.*"},
		"another key of this fingerprint": {twin(t, de), offer.Key.Pattern},
		"another user ID":                 {named, offer.Key.Pattern},
	} {
		if _, _, err := set.Import(site, other.key, other.pattern, offer.Shown); err == nil || !strings.Contains(err.Error(), "not the key that was shown") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := load(t, site).List(); len(got.Keys) != 1 {
		t.Fatalf("a refused import saved %+v", got)
	}
	next, key, err := set.Import(site, de, offer.Key.Pattern, offer.Shown)
	if err != nil || key.info().Pattern != offer.Key.Pattern {
		t.Fatalf("imported %s, %v", key, err)
	}
	if _, err := next.Offer(de, "de.*"); err == nil || !strings.Contains(err.Error(), "there already: "+deKey) {
		t.Errorf("a key that is there: %v", err)
	}
	if _, err := set.Offer(de, "*"); err == nil || !strings.Contains(err.Error(), "all groups") {
		t.Errorf("all groups: %v", err)
	}
}

func TestTheListSaysWhichKeysAreWeak(t *testing.T) {
	t.Parallel()
	_, set := newSite(t)
	type strength struct {
		algorithm string
		bits      int
		weak      bool
	}
	got := map[string]strength{}
	for _, key := range set.List().Keys {
		got[key.Fingerprint] = strength{key.Algorithm, key.Bits, key.Weak}
	}
	if want := map[string]strength{deKey: {"RSA", 1024, true}, big8Key: {"RSA", 4096, false}}; !maps.Equal(got, want) {
		t.Errorf("keys %v; want %v", got, want)
	}
	for size, weak := range map[int]bool{2047: true, 2048: false} {
		if got := (Key{Key: pgpcontrol.Key{Bits: size}}).info().Weak; got != weak {
			t.Errorf("a key of %d bits is weak: %v", size, got)
		}
	}
}
