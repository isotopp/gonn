package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gonn/internal/admission"
	"gonn/internal/control"
	"gonn/internal/controlkeys"
	"gonn/internal/metadata"
	"gonn/internal/pgpcontrol"
	"gonn/internal/site"
)

const deKeyFile = "../../internal/controlkeys/keys/de.asc"

// keySite is a daemon without keys, and what it entered in the journal.
type keySite struct {
	*daemon
	entered []metadata.JournalEntry
}

func newKeySite(t *testing.T, gpg string) *keySite {
	t.Helper()
	dir := t.TempDir()
	s := &keySite{daemon: &daemon{site: dir, admission: admission.New(admission.Options{Site: dir}),
		cfg: site.Config{Controls: site.ControlSettings{GPG: site.Text(gpg)}}}}
	s.journal = journalFunc(func(_ context.Context, entry metadata.JournalEntry) error {
		s.entered = append(s.entered, entry)
		return nil
	})
	return s
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// packet is a packet of a key file, with a length of two bytes.
func packet(tag byte, body string) string {
	return string([]byte{0x81 | tag<<2, byte(len(body) >> 8), byte(len(body))}) + body
}

func (s *keySite) keyAction(t *testing.T, action string, args ...string) (control.Response, error) {
	t.Helper()
	return s.respondToWeb(t.Context(), "kris", control.Request{Action: action, Args: args})
}

// What the command refuses is refused in both steps, in words for the browser, and
// nothing is saved.
func TestKeyFilesThatAreRefused(t *testing.T) {
	t.Parallel()
	s := newKeySite(t, "off")
	de, big8 := readFile(t, deKeyFile), readFile(t, big8KeyFile)
	for _, c := range []struct{ name, file, pattern, want string }{
		{"a secret key", "-----BEGIN PGP PRIVATE KEY BLOCK-----\n\n-----END PGP PRIVATE KEY BLOCK-----\n", "de.*", "it has a secret key"},
		{"a secret key after a public one", de + "-----BEGIN PGP PRIVATE KEY BLOCK-----\n", "de.*", "it has a secret key"},
		{"a secret key that calls itself public", packet(5, "x"), "de.*", "it has a secret key"},
		{"two keys", de + big8, "de.*", "it has 2 keys"},
		{"none", "Hello\n", "de.*", "it has no public key"},
		{"nothing", "", "de.*", "it has no public key"},
		{"too much", strings.Repeat("\n", pgpcontrol.MaxKeyBytes+1), "de.*", "larger than 256 KiB"},
		{"damaged", strings.Replace(de, "mQCNA", "mQCNB", 1), "de.*", "damaged"},
		{"all groups", de, "*", "all groups"},
		{"no groups", de, "", "selects no group"},
		{"an option as a group", de, "--keyring=/etc/passwd", "invalid group pattern"},
	} {
		file := base64.StdEncoding.EncodeToString([]byte(c.file))
		for _, action := range []string{"controlkey.look", "controlkey.import"} {
			_, err := s.keyAction(t, action, file, c.pattern)
			refusal, ok := err.(*control.Refusal)
			if !ok || !strings.Contains(refusal.Words, c.want) {
				t.Errorf("%s, %s: %v; want %q", action, c.name, err, c.want)
			}
		}
	}
	if _, err := s.keyAction(t, "controlkey.look", "no base64!", "de.*"); err == nil || !strings.Contains(err.Error(), "not base64") {
		t.Errorf("no base64: %v", err)
	}
	if files, err := os.ReadDir(s.site); err != nil || len(files) != 0 || len(s.controlKeys.List().Keys) != 0 {
		t.Errorf("there are %v, %v", files, err)
	}
	for _, entry := range s.entered {
		if entry.Action != "controlkey.import" || strings.Contains(entry.Details+entry.Error, "PRIVATE") {
			t.Errorf("entered %+v", entry)
		}
	}
}

// A key is shown, and then only this one is taken. The text in it reaches no
// argument of GnuPG, and no file but the two of the keys.
func TestAHostileKeyIsOnlyData(t *testing.T) {
	t.Parallel()
	program, asked := filepath.Join(t.TempDir(), "gpg1"), filepath.Join(t.TempDir(), "asked")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" >>'" + asked + "'\necho 'gpg (GnuPG) 1.4.23'\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	s := newKeySite(t, program)
	names := []string{"--output=/tmp/evil", "x\n  enabled: false\n--import", "$(touch evil) `touch evil` ../../evil", "\u202eevil<script>"}
	key, err := pgpcontrol.ParseKeyFile([]byte(readFile(t, big8KeyFile)))
	if err != nil {
		t.Fatal(err)
	}
	file := string(key.Data)
	for _, name := range names {
		file += packet(13, name)
	}
	text := base64.StdEncoding.EncodeToString([]byte(file))

	resp, err := s.keyAction(t, "controlkey.look", text, "comp.*, !comp.test")
	if err != nil {
		t.Fatal(err)
	}
	var offer controlkeys.Offer
	if err := json.Unmarshal(resp.Data, &offer); err != nil {
		t.Fatal(err)
	}
	want := []string{"news.announce.newgroups", "--output=/tmp/evil", "x?  enabled: false?--import", "$(touch evil) `touch evil` ../../evil", "?evil<script>"}
	if !reflect.DeepEqual(offer.Key.UserIDs, want) || offer.Key.Bits != 4096 || offer.Key.Pattern != "comp.*,!comp.test" {
		t.Errorf("offered %+v", offer)
	}
	if _, err := os.Stat(asked); err == nil || len(s.entered) != 0 || len(s.controlKeys.List().Keys) != 0 {
		t.Errorf("looking did something: %v, %+v", err, s.entered)
	}

	for name, args := range map[string][]string{
		"another file":   {base64.StdEncoding.EncodeToString(key.Data), "comp.*,!comp.test", offer.Shown},
		"other groups":   {text, "comp.*", offer.Shown},
		"nothing shown":  {text, "comp.*,!comp.test", ""},
		"something else": {text, "comp.*,!comp.test", offer.Key.Fingerprint},
	} {
		if _, err := s.keyAction(t, "controlkey.import", args...); err == nil || !strings.Contains(err.Error(), "shown") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(s.controlKeys.List().Keys) != 0 {
		t.Fatal("a key that was not shown is there")
	}
	s.entered = nil
	if _, err := s.keyAction(t, "controlkey.import", text, "comp.*,!comp.test", offer.Shown); err != nil {
		t.Fatal(err)
	}
	if loaded, err := controlkeys.Load(s.site); err != nil || !reflect.DeepEqual(loaded.List().Keys, []controlkeys.Info{offer.Key}) {
		t.Errorf("saved %+v, %v; want what was shown", loaded.List(), err)
	}
	if len(s.entered) != 1 || s.entered[0].By != "kris" || !reflect.DeepEqual(s.entered[0].About, []string{key.Fingerprint}) ||
		s.entered[0].Details != "patterns=comp.*,!comp.test" {
		t.Errorf("entered %+v", s.entered)
	}
	if got := readFile(t, asked); strings.Contains(got, "evil") || strings.Contains(got, "comp") || !strings.Contains(got, "--keyring\n") {
		t.Errorf("GnuPG got these arguments:\n%s", got)
	}
	files, err := os.ReadDir(s.site)
	if err != nil || len(files) != 2 || files[0].Name() != controlkeys.KeyringFile || files[1].Name() != controlkeys.SettingsFile {
		t.Errorf("there are %v, %v", files, err)
	}
}
