package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/site"
)

// A reload that finds site.yaml or a peer's identity file unreadable or
// damaged changes nothing: the daemon keeps the configuration it had, also
// what the reload would have changed in the other files, and it goes on
// taking articles under it (US-05 of the test review). Earlier tests show
// the same for an invalid value in site.yaml (TestLocalControlReload), a
// readable secret file (TestSecretFilesReadableByOthersAreRefused), a
// peer file with a wrong YAML type (TestRejectedPeerChangesLeaveActiveAgreement), and
// the groups, reader, storage and subscription files.

// damages turn a configuration file into one a reload must refuse.
var damages = []struct {
	name   string
	damage func(t *testing.T, path string)
}{
	{"not YAML", func(t *testing.T, path string) {
		writeFile(t, path, "transit: [not closed\n")
	}},
	{"empty", func(t *testing.T, path string) {
		writeFile(t, path, "")
	}},
	{"cut in half", func(t *testing.T, path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, string(data[:len(data)/2]))
	}},
	{"unreadable", func(t *testing.T, path string) {
		chmod(t, path, 0)
		t.Cleanup(func() { _ = os.Chmod(path, 0600) })
	}},
}

func TestReloadWithADamagedSiteOrPeerFileKeepsTheOldConfiguration(t *testing.T) {
	t.Parallel()
	for _, target := range []struct {
		name, file string
		// names is what the refusal names.
		names string
		// change makes a valid change elsewhere, which the failed
		// reload must not apply either, and check that it applied.
		change func(t *testing.T, s *syncRoundSite) (check func())
	}{
		{"site.yaml", site.File, "site.yaml", addReloadedGroup},
		{"peer identity", filepath.Join("peers", "upstream", "identity.yaml"), "upstream", changePathIdentity},
	} {
		for _, d := range damages {
			t.Run(target.name+" "+d.name, func(t *testing.T) {
				t.Parallel()
				s := newSyncRoundSite(t)
				before := configuration(s)
				applied := target.change(t, s)
				path := filepath.Join(s.site, target.file)
				good, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				d.damage(t, path)

				if output := controlTestCommand(t, s.binary, s.site, false, "reload"); !strings.Contains(output, target.names) {
					t.Fatalf("refused reload: %s; want it to name %s", output, target.names)
				}
				if after := configuration(s); after != before {
					t.Fatalf("a failed reload changed the configuration:\n%s\nwant\n%s", after, before)
				}
				// The inbound peer still feeds under the old configuration.
				s.feed("after-failed-reload", 1, 0, 0, "accepted after a failed reload\r\n")

				// With the file repaired, the reload applies.
				chmod(t, path, 0600)
				writeFile(t, path, string(good))
				s.control("reload")
				applied()
			})
		}
	}
}

// configuration returns what the daemon runs with: its settings, carried
// groups, and the two peers.
func configuration(s *syncRoundSite) string {
	s.t.Helper()
	return strings.Join([]string{
		s.control("config", "show"),
		s.control("group", "list"),
		s.control("peer", "status", "upstream"),
		s.control("peer", "status", "down"),
	}, "\n")
}

// addReloadedGroup adds local.reloaded to groups.yaml.
func addReloadedGroup(t *testing.T, s *syncRoundSite) func() {
	path := filepath.Join(s.site, "groups.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Indented as the file's entries are, which is how gonn last saved it.
	indent, _, found := strings.Cut(string(data), "- name: ")
	if !found {
		t.Fatalf("groups.yaml has no entry to follow:\n%s", data)
	}
	indent = indent[strings.LastIndex(indent, "\n")+1:]
	writeFile(t, path, string(data)+indent+"- name: local.reloaded\n"+indent+"  moderated: false\n")
	return func() {
		t.Helper()
		if list := s.control("group", "list"); !strings.Contains(list, "local.reloaded") {
			t.Fatalf("groups after the reload:\n%s\nwant local.reloaded", list)
		}
	}
}

// changePathIdentity sets a new path identity in site.yaml.
func changePathIdentity(t *testing.T, s *syncRoundSite) func() {
	editSiteConfig(t, s.site, func(cfg *site.Config) { cfg.PathIdentity = "reloaded.example.net" })
	return func() {
		t.Helper()
		if shown := s.control("config", "show"); !strings.Contains(shown, "path-identity: reloaded.example.net") {
			t.Fatalf("configuration after the reload:\n%s\nwant the new path identity", shown)
		}
	}
}

// writeFile replaces the content of the file at path, keeping its mode.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
