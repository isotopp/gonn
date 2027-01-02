package site

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/sitefile"

	"go.yaml.in/yaml/v3"
)

// site.yaml has a format version (US-07 of the one-nntp-listener epic). A
// file without one is version 1, which had a listener pair for transit and
// one for the reader service. Reading it migrates it to version 2 in
// memory; Migrate writes the result and keeps the original.

// migrateText migrates the site.yaml text, as ReadKeys does, and returns
// the result as gonn would write it, the version it came from and the
// changes it reports.
func migrateText(t *testing.T, text string) (string, int, []string, error) {
	t.Helper()
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(text), &document); err != nil {
		t.Fatal(err)
	}
	from, changes, err := migrateDocument(&document)
	if err != nil {
		return "", from, changes, err
	}
	out, err := sitefile.MarshalYAML(&document)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), from, changes, nil
}

// readV1 reads text, a version 1 site.yaml without the settings that have
// no default, as gonn serve would, and returns the configuration and the
// changes of the migration.
func readV1(t *testing.T, text string) (Config, []string) {
	t.Helper()
	cfg, err := Read(writeSite(t, minimalSite+text))
	if err != nil {
		t.Fatalf("Read: %v\n%s", err, text)
	}
	_, _, changes, err := migrateText(t, minimalSite+text)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, changes
}

// containsAll reports whether one of changes contains every part.
func containsAll(changes []string, parts ...string) bool {
	for _, change := range changes {
		all := true
		for _, part := range parts {
			all = all && strings.Contains(change, part)
		}
		if all {
			return true
		}
	}
	return false
}

// Each row of the US-07 table: the listener addresses, nntp.enabled and
// concurrency.max-sessions.
func TestVersion1BecomesVersion2(t *testing.T) {
	for _, tc := range []struct {
		name   string
		v1     string
		want   NNTPSettings
		reader bool
		max    Text
		// change lists the parts of one reported change.
		change []string
	}{
		{
			name:   "only the transit addresses are set",
			v1:     "transit:\n  enabled: true\n  implicit-tls: 127.0.0.1:1564\n  starttls: 127.0.0.1:1118\n",
			want:   NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1564", StartTLS: "127.0.0.1:1118"},
			change: []string{"nntp.implicit-tls", "127.0.0.1:1564", "transit.implicit-tls"},
		},
		{
			name:   "only the reader addresses are set",
			v1:     "reader:\n  enabled: true\n  implicit-tls: 127.0.0.1:1563\n  starttls: 127.0.0.1:1119\n",
			want:   NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1563", StartTLS: "127.0.0.1:1119"},
			reader: true,
			change: []string{"nntp.starttls", "127.0.0.1:1119", "reader.starttls"},
		},
		{
			name:   "an empty address is not set",
			v1:     "transit:\n  enabled: true\n  implicit-tls: 127.0.0.1:1564\n  starttls: \"\"\nreader:\n  implicit-tls: \"\"\n  starttls: 127.0.0.1:1119\n",
			want:   NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1564", StartTLS: "127.0.0.1:1119"},
			change: []string{"nntp.implicit-tls", "127.0.0.1:1564"},
		},
		{
			name:   "both are set and equal",
			v1:     "transit:\n  enabled: true\n  implicit-tls: 127.0.0.1:1563\nreader:\n  enabled: true\n  implicit-tls: 127.0.0.1:1563\n",
			want:   NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1563"},
			reader: true,
			change: []string{"nntp.implicit-tls", "127.0.0.1:1563", "transit.implicit-tls", "reader.implicit-tls"},
		},
		{
			name: "both are set and differ, and the reader's wins",
			v1: "transit:\n  enabled: true\n  implicit-tls: 127.0.0.1:1564\n  starttls: 127.0.0.1:1118\n" +
				"reader:\n  enabled: false\n  implicit-tls: 127.0.0.1:1563\n  starttls: 127.0.0.1:1119\n",
			want: NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1563", StartTLS: "127.0.0.1:1119"},
			// The address that is no longer used is named.
			change: []string{"nntp.implicit-tls", "127.0.0.1:1563", "transit.implicit-tls 127.0.0.1:1564", "no longer used"},
		},
		{
			name:   "transit off and readers on turns the listeners on",
			v1:     "transit:\n  enabled: false\n  implicit-tls: 127.0.0.1:1564\nreader:\n  enabled: true\n  implicit-tls: 127.0.0.1:1563\n",
			want:   NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1563"},
			reader: true,
			change: []string{"nntp.enabled", "true", "transit.enabled", "reader.enabled"},
		},
		{
			name:   "transit and readers off keeps the listeners off",
			v1:     "transit:\n  enabled: false\n  implicit-tls: 127.0.0.1:1564\nreader:\n  enabled: false\n",
			want:   NNTPSettings{Implicit: "127.0.0.1:1564"},
			change: []string{"nntp.enabled", "false"},
		},
		{
			// Version 1 read a missing transit.enabled as off, as version 2
			// reads a missing nntp.enabled.
			name: "no transit.enabled and readers off leaves nntp.enabled out",
			v1:   "transit:\n  implicit-tls: 127.0.0.1:1564\n",
			want: NNTPSettings{Implicit: "127.0.0.1:1564"},
		},
		{
			name:   "max-sessions doubles",
			v1:     "transit:\n  enabled: true\n  implicit-tls: 127.0.0.1:1564\nconcurrency:\n  max-sessions: 100\n",
			want:   NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1564"},
			max:    "200",
			change: []string{"concurrency.max-sessions", "200", "100"},
		},
		{
			name: "unset max-sessions stays unset",
			v1:   "transit:\n  enabled: true\n  implicit-tls: 127.0.0.1:1564\nconcurrency:\n  threads: 4\n",
			want: NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1564"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, changes := readV1(t, tc.v1)
			if cfg.NNTP != tc.want || cfg.Reader.Enabled != tc.reader || cfg.Concurrency.MaxSessions != tc.max {
				t.Errorf("migrated to nntp %+v, reader.enabled %v, max-sessions %q; want %+v, %v, %q",
					cfg.NNTP, cfg.Reader.Enabled, cfg.Concurrency.MaxSessions, tc.want, tc.reader, tc.max)
			}
			if tc.change != nil && !containsAll(changes, tc.change...) {
				t.Errorf("no change names all of %q; changes:\n%s", tc.change, strings.Join(changes, "\n"))
			}
			if !containsAll(changes, "version: 3") {
				t.Errorf("no change names the version; changes:\n%s", strings.Join(changes, "\n"))
			}
			out, _, _, err := migrateText(t, minimalSite+tc.v1)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out, "transit:") || strings.Contains(out, "implicit-tls") && !strings.Contains(out, "nntp:") {
				t.Errorf("the migrated file keeps a listener key of version 1:\n%s", out)
			}
			if !strings.HasPrefix(out, "version: 3\n") {
				t.Errorf("the migrated file does not start with version: 3:\n%s", out)
			}
		})
	}
}

// What the migration can't decide stops it: a value it can't double, and
// a version 1 file that already holds the key it would write.
func TestAMigrationThatCannotDecideIsRefused(t *testing.T) {
	for _, tc := range []struct{ v1, want string }{
		{"concurrency:\n  max-sessions: many\n", "concurrency.max-sessions"},
		{"transit:\n  implicit-tls: 127.0.0.1:1564\nnntp:\n  implicit-tls: 127.0.0.1:1563\n", "nntp.implicit-tls"},
		{"transit:\n  enabled: true\nnntp:\n  enabled: true\n", "nntp.enabled"},
	} {
		dir := writeSite(t, minimalSite+tc.v1)
		if _, err := Read(dir); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Read of\n%s= %v; want it refused, naming %s", tc.v1, err, tc.want)
		}
		if _, err := Migrate(dir); err == nil {
			t.Errorf("Migrate of\n%saccepted it", tc.v1)
		}
		unchanged(t, dir, minimalSite+tc.v1)
	}
}

// unchanged checks that site.yaml in dir still holds text and that no copy
// of an older version was made.
func unchanged(t *testing.T, dir, text string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != text {
		t.Errorf("site.yaml changed to\n%s\nwant\n%s", data, text)
	}
	if _, err := os.Lstat(filepath.Join(dir, File+".v1")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("site.yaml.v1: %v; want none", err)
	}
}

// The operator's comments and the order of the keys survive, those of
// the removed keys on the keys that replace them.
func TestTheMigrationKeepsCommentsAndOrder(t *testing.T) {
	v1 := `# Operator notes for this site.

path-identity: gonn # the Path name
# The peers.
transit:
  # Peers connect here.
  enabled: true # on since 2025
  implicit-tls: 127.0.0.1:1564 # the peers' port
  starttls: 127.0.0.1:1118
  # Most CHECK commands awaiting a reply on each streaming connection to a downstream.
  # outbound-window: 256
reader:
  enabled: false
  # Readers connect here.
  implicit-tls: 127.0.0.1:1563
  starttls: 127.0.0.1:1119
  posts-per-hour: 60 # per account
# Sizes.
concurrency:
  max-sessions: 64 # per service
` + minimalSite + "# The end of the file.\n"
	out, from, _, err := migrateText(t, v1)
	if err != nil {
		t.Fatal(err)
	}
	if from != 1 {
		t.Errorf("migrated from version %d; want 1", from)
	}
	for _, comment := range []string{
		"# Operator notes for this site.", "# the Path name", "# The peers.", "# Peers connect here.",
		"# on since 2025", "# the peers' port", "# Readers connect here.", "# per account", "# Sizes.",
		"# per service", "# The end of the file.",
		"# Most CHECK commands awaiting a reply on each streaming connection to a downstream.", "outbound-window: 256",
	} {
		if !strings.Contains(out, comment) {
			t.Errorf("the migrated file lost %q:\n%s", comment, out)
		}
	}
	// The listener pair takes the place of the transit section, and the
	// other keys keep their order.
	order := []string{"version: 3", "path-identity:", "nntp:", "  enabled: true", "  implicit-tls: 127.0.0.1:1563", "  starttls: 127.0.0.1:1119", "reader:", "  enabled: false", "  posts-per-hour: 60", "concurrency:", "  max-sessions: 128", "tls:", "paths:"}
	at := 0
	for _, want := range order {
		i := strings.Index(out[at:], want)
		if i < 0 {
			t.Fatalf("the migrated file lacks %q after offset %d:\n%s", want, at, out)
		}
		at += i + len(want)
	}
	// The commented-out outbound-window stays in a commented-out transit
	// section, as gonn init writes it.
	if !strings.Contains(out, "# transit:\n#   # Most CHECK commands awaiting a reply on each streaming connection to a downstream.\n#   outbound-window: 256\n") {
		t.Errorf("the commented-out outbound-window is not under a commented-out transit section:\n%s", out)
	}
	if _, err := Read(writeSite(t, out)); err != nil {
		t.Errorf("the migrated file does not read: %v\n%s", err, out)
	}
}

// The version: missing is 1, 1 is migrated, 2 is read as it is, and any
// other is refused, named.
func TestTheVersionOfSiteYAML(t *testing.T) {
	v1 := "transit:\n  enabled: true\n  implicit-tls: 127.0.0.1:1564\n"
	v2 := "nntp:\n  enabled: true\n  implicit-tls: 127.0.0.1:1564\n"
	for _, tc := range []struct {
		name, text string
		from       int
		refused    string
	}{
		{"missing", minimalSite + v1, 1, ""},
		{"1", "version: 1\n" + minimalSite + v1, 1, ""},
		{"2", "version: 2\n" + minimalSite + v2, 2, ""},
		{"3", "version: 3\n" + minimalSite + v2, 3, ""},
		{"4", "version: 4\n" + minimalSite + v2, 0, "version 4"},
		{"0", "version: 0\n" + minimalSite + v2, 0, "version 0"},
		{"not a number", "version: two\n" + minimalSite + v2, 0, `"two"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeSite(t, tc.text)
			cfg, err := Read(dir)
			if tc.refused != "" {
				if err == nil || !strings.Contains(err.Error(), tc.refused) {
					t.Errorf("Read = %v; want it refused, naming %s", err, tc.refused)
				}
				if _, err := Migrate(dir); err == nil || !strings.Contains(err.Error(), tc.refused) {
					t.Errorf("Migrate = %v; want it refused, naming %s", err, tc.refused)
				}
				unchanged(t, dir, tc.text)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.NNTP != (NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1564"}) {
				t.Errorf("nntp = %+v; want it on at 127.0.0.1:1564", cfg.NNTP)
			}
			// Reading migrates in memory only.
			unchanged(t, dir, tc.text)
			_, from, changes, err := migrateText(t, tc.text)
			if err != nil || from != tc.from {
				t.Errorf("migrated from version %d, %v; want %d", from, err, tc.from)
			}
			if tc.from == CurrentVersion && len(changes) > 0 {
				t.Errorf("a current file reports changes: %q", changes)
			}
		})
	}
}

// A version 2 file that holds a key of version 1 is refused, naming the key that
// replaces it, since only a file of version 1 may have it.
func TestAVersion2FileWithARemovedKeyIsRefused(t *testing.T) {
	dir := writeSite(t, "version: 2\n"+minimalSite+"transit:\n  starttls: 127.0.0.1:1118\n")
	if _, err := Read(dir); err == nil || !strings.Contains(err.Error(), "nntp.starttls") {
		t.Errorf("Read = %v; want it refused, naming nntp.starttls", err)
	}
}

// Migrate writes the current version and keeps the original as
// site.yaml.v1, but never overwrites an older copy.
func TestMigrateKeepsTheOriginal(t *testing.T) {
	v1 := minimalSite + "# The peers.\ntransit:\n  enabled: true\n  implicit-tls: 127.0.0.1:1564\n"
	for _, existing := range []string{"", "an older copy\n"} {
		dir := writeSite(t, v1)
		backup := filepath.Join(dir, File+".v1")
		if existing != "" {
			if err := os.WriteFile(backup, []byte(existing), 0600); err != nil {
				t.Fatal(err)
			}
		}
		migration, err := Migrate(dir)
		if err != nil {
			t.Fatal(err)
		}
		if migration.From != 1 || migration.Backup != backup || migration.BackupKept != (existing != "") || len(migration.Changes) == 0 {
			t.Errorf("Migrate = %+v; want from 1, backup %s, kept %v, with changes", migration, backup, existing != "")
		}
		data, err := os.ReadFile(filepath.Join(dir, File))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "version: 3\n") || !strings.Contains(string(data), "# The peers.") || strings.Contains(string(data), "transit") {
			t.Errorf("site.yaml after Migrate:\n%s", data)
		}
		saved, err := os.ReadFile(backup)
		if err != nil {
			t.Fatal(err)
		}
		if want := existing; want == "" && string(saved) != v1 || want != "" && string(saved) != want {
			t.Errorf("site.yaml.v1 holds\n%s", saved)
		}

		// The file is current now, so a second Migrate does nothing.
		again, err := Migrate(dir)
		if err != nil || again.From != CurrentVersion || len(again.Changes) > 0 || again.Backup != "" {
			t.Errorf("second Migrate = %+v, %v; want nothing done", again, err)
		}
		if after, _ := os.ReadFile(filepath.Join(dir, File)); string(after) != string(data) {
			t.Errorf("second Migrate rewrote site.yaml:\n%s", after)
		}
	}
}

// gonn init and every save write the current version.
func TestInitAndSavesWriteTheCurrentVersion(t *testing.T) {
	_, text := initSiteYAML(t)
	if !strings.HasPrefix(text, "version: 3\n") {
		t.Errorf("init wrote\n%s", text)
	}
	path := filepath.Join(t.TempDir(), File)
	if err := os.WriteFile(path, []byte("# notes\n"+minimalSite), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Read(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if err := sitefile.UpdateYAML(path, cfg); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "version: 3\n") {
		t.Errorf("a save wrote\n%s", data)
	}
}

// The variables of the removed keys stop the start, naming the variable
// that replaces each.
func TestTheRemovedVariablesAreRefused(t *testing.T) {
	for old, replacement := range map[string]string{
		"GONN_TRANSIT_ENABLED":      "GONN_NNTP_ENABLED",
		"GONN_TRANSIT_IMPLICIT_TLS": "GONN_NNTP_IMPLICIT_TLS",
		"GONN_TRANSIT_STARTTLS":     "GONN_NNTP_STARTTLS",
		"GONN_READER_IMPLICIT_TLS":  "GONN_NNTP_IMPLICIT_TLS",
		"GONN_READER_STARTTLS":      "GONN_NNTP_STARTTLS",
		"GONN_CONTROLS_GPG":         "GONN_CONTROLS_CHECK_SIGNATURES",
	} {
		env := func(name string) (string, bool) { return "", name == old }
		err := RefuseRemovedVariables(env)
		if err == nil || !strings.Contains(err.Error(), old) || !strings.Contains(err.Error(), replacement) {
			t.Errorf("with %s set: %v; want it refused, naming %s", old, err, replacement)
		}
	}
	if err := RefuseRemovedVariables(func(name string) (string, bool) {
		return "x", name == "GONN_NNTP_STARTTLS" || name == "GONN_READER_ENABLED"
	}); err != nil {
		t.Errorf("with current variables: %v", err)
	}
}

// Of controls.gpg only off lives on, since gonn needs no GnuPG any more. The
// comments of the operator stay.
func TestVersion3HasNoGnuPG(t *testing.T) {
	const others = "  # Ours.\n  max-pending: 7\n"
	for name, test := range map[string]struct {
		controls string
		on       bool
		want     string // in the file
		change   string
	}{
		"off":                 {"controls:\n  # No checks here.\n  gpg: off # for now\n" + others, false, "  # No checks here.\n  check-signatures: false # for now\n" + others, "controls.check-signatures: false"},
		"off, quoted":         {"controls:\n  gpg: \"off\"\n", false, "  check-signatures: false\n", "controls.check-signatures: false"},
		"a path":              {"controls:\n  gpg: /opt/gpg1 # built by hand\n" + others, true, others, "controls.gpg: removed, was /opt/gpg1"},
		"a path, alone":       {"controls:\n  gpg: gpg1\n", true, "", "controls.gpg: removed, was gpg1"},
		"nothing":             {"controls:\n" + others, true, others, ""},
		"no such section":     {"", true, "", ""},
		"off, from version 1": {"controls:\n  gpg: off\ntransit:\n  enabled: true\n  starttls: 127.0.0.1:1119\n", false, "check-signatures: false", "controls.check-signatures: false"},
	} {
		t.Run(name, func(t *testing.T) {
			version := "version: 2\n"
			if strings.Contains(test.controls, "transit:") {
				version = ""
			}
			dir := writeSite(t, version+minimalSite+test.controls)
			before, err := Read(dir)
			if err != nil || before.Controls.CheckSignatures != test.on {
				t.Fatalf("read as %v, %v", before.Controls.CheckSignatures, err)
			}
			migration, err := Migrate(dir)
			if err != nil || test.change != "" && !containsAll(migration.Changes, test.change) {
				t.Errorf("changes %q, %v; want %q", migration.Changes, err, test.change)
			}
			data, err := os.ReadFile(filepath.Join(dir, File))
			if err != nil || !strings.Contains(string(data), "version: 3\n") || !strings.Contains(string(data), test.want) || strings.Contains(string(data), "gpg") {
				t.Errorf("site.yaml, %v:\n%s", err, data)
			}
			after, err := Read(dir)
			if err != nil || after.Controls != before.Controls {
				t.Errorf("read again as %+v, %v; want %+v", after.Controls, err, before.Controls)
			}
		})
	}
	for text, want := range map[string]string{
		"version: 2\n" + minimalSite + "controls:\n  gpg: off\n  check-signatures: true\n": "both controls.check-signatures and controls.gpg",
		"version: 3\n" + minimalSite + "controls:\n  gpg: off\n":                           "controls.check-signatures replaces it",
	} {
		if _, err := Read(writeSite(t, text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v; want %q in it for\n%s", err, want, text)
		}
	}
}
