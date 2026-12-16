package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestCommandsKeepTheOperatorsComments annotates every file an operator
// edits with head, line and foot comments around a value a command then
// changes, runs that command, and checks the file is the annotated file
// with only the command's change.
func TestCommandsKeepTheOperatorsComments(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	control := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	password := func(secret string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "password")
		if err := os.WriteFile(path, []byte(secret+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("groups.yaml", func(t *testing.T) {
		path := filepath.Join(site, "groups.yaml")
		control("group", "add", "local.a")
		annotated := annotateFile(t, path, [][2]string{
			{"groups:\n", "# Carried groups.\ngroups:\n"},
			{"  - name: local.a\n", "  # The first group.\n  - name: local.a # local only\n"},
			{"    moderated: false\n", "    # Before moderated.\n    moderated: false # beside moderated\n    # After moderated.\n"},
		})
		control("group", "add", "local.b")
		control("group", "moderate", "local.a", "true")
		assertFileContent(t, path, strings.Replace(annotated, "moderated: false #", "moderated: true #", 1)+
			"  - name: local.b\n    moderated: false\n")
	})

	t.Run("readers.yaml", func(t *testing.T) {
		path := filepath.Join(site, "nnrp", "readers.yaml")
		control("reader", "add", "bob", "--groups", "local.*", "--password-file", password("bob-first"))
		bob := readerAccount(t, path, "bob")
		annotated := annotateFile(t, path, [][2]string{
			{"users:\n", "# Reader logins.\nusers:\n"},
			{"  - username: bob\n", "  # Bob reads at home.\n  - username: bob # since 2026\n"},
			{"    verifier: ", "    # Rotated yearly.\n    verifier: "},
			{"    groups: local.*\n", "    groups: local.* # beside the groups\n    # After Bob.\n"},
		})
		// alice sorts before bob, so a match by position would give her
		// Bob's comments.
		control("reader", "add", "alice", "--password-file", password("alice-first"))
		control("reader", "rotate", "bob", "--password-file", password("bob-second"))
		rotated := readerAccount(t, path, "bob")
		if rotated.Verifier == bob.Verifier {
			t.Fatal("reader rotate kept bob's verifier")
		}
		alice := readerAccount(t, path, "alice")
		want := strings.Replace(annotated, "verifier: "+bob.Verifier+"\n", "verifier: "+rotated.Verifier+"\n", 1)
		want = strings.Replace(want, "  # Bob reads at home.\n",
			"  - username: alice\n    account-id: "+alice.AccountID+"\n    verifier: "+alice.Verifier+"\n  # Bob reads at home.\n", 1)
		assertFileContent(t, path, want)
	})

	t.Run("storage.yaml and storage-proposed.yaml", func(t *testing.T) {
		active := filepath.Join(site, "storage.yaml")
		proposed := filepath.Join(site, "storage-proposed.yaml")
		control("storage", "buffer", "add", "extra", "--size", "64KiB")
		control("storage", "sync")
		annotatedActive := annotateFile(t, active, [][2]string{
			{"buffers:\n", "# Article storage.\nbuffers:\n"},
			{"  - name: default\n    size: 1 GiB\n", "  # Made by init.\n  - name: default # the first buffer\n    size: 1 GiB\n    # After the default buffer.\n"},
			{"rules:\n", "# Where articles go.\nrules:\n"},
		})

		control("storage", "buffer", "add", "later", "--size", "64KiB")
		annotatedProposed := annotateFile(t, proposed, [][2]string{
			{"buffers:\n", "# The next storage.\nbuffers:\n"},
			{"  - name: later\n    size: 64 KiB\n", "  # Added for the test.\n  - name: later # proposed\n    size: 64 KiB # beside the size\n    # After later.\n"},
		})
		control("storage", "buffer", "add", "more", "--size", "64KiB")
		wantProposed := strings.Replace(annotatedProposed, "metabufs:\n", "  - name: more\n    size: 64 KiB\nmetabufs:\n", 1)
		wantProposed = strings.Replace(wantProposed, "rules:\n", "  - name: more\n    members:\n      - more\nrules:\n", 1)
		assertFileContent(t, proposed, wantProposed)

		control("storage", "sync")
		wantActive := strings.Replace(annotatedActive, "metabufs:\n", "  - name: later\n    size: 64 KiB\n  - name: more\n    size: 64 KiB\nmetabufs:\n", 1)
		wantActive = strings.Replace(wantActive, "# Where articles go.\n",
			"  - name: later\n    members:\n      - later\n  - name: more\n    members:\n      - more\n# Where articles go.\n", 1)
		assertFileContent(t, active, wantActive)
	})

	t.Run("identity.yaml", func(t *testing.T) {
		path := filepath.Join(site, "peers", "down", "identity.yaml")
		control("peer", "outbound", "set", "down", "127.0.0.1:1", "down-login", "--password-file", password("down-first"))
		annotated := annotateFile(t, path, [][2]string{
			{"outbound:\n", "# The downstream peer.\noutbound:\n"},
			{"  address: 127.0.0.1:1\n", "  # Their transit listener.\n  address: 127.0.0.1:1 # moves next year\n  # After the address.\n"},
		})
		control("peer", "outbound", "set", "down", "127.0.0.1:2", "down-login", "--password-file", password("down-second"))
		want := strings.Replace(annotated, "address: 127.0.0.1:1 #", "address: 127.0.0.1:2 #", 1)
		assertFileContent(t, path, strings.Replace(want, "password: down-first\n", "password: down-second\n", 1))
	})

	t.Run("allowed.yaml", func(t *testing.T) {
		path := filepath.Join(site, "peers", "down", "allowed.yaml")
		control("peer", "subscription", "limit", "down", "local.*")
		annotated := annotateFile(t, path, [][2]string{
			{"groups: local.*\n", "# What down may take.\ngroups: local.* # local groups only\n# The end of the file.\n"},
		})
		control("peer", "subscription", "limit", "down", "local.*,comp.*")
		assertFileContent(t, path, strings.Replace(annotated, "groups: local.* #", "groups: local.*,comp.* #", 1))
	})
}

// annotateFile applies edits, each replacing its first string once, to
// the file at path, writes the result back and returns it.
func annotateFile(t *testing.T, path string, edits [][2]string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	annotated := string(data)
	for _, edit := range edits {
		if !strings.Contains(annotated, edit[0]) {
			t.Fatalf("%s lacks %q:\n%s", path, edit[0], annotated)
		}
		annotated = strings.Replace(annotated, edit[0], edit[1], 1)
	}
	if err := os.WriteFile(path, []byte(annotated), 0600); err != nil {
		t.Fatal(err)
	}
	return annotated
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Fatalf("%s is\n%s\nwant\n%s", path, data, want)
	}
}

type commentTestAccount struct {
	Username  string `yaml:"username"`
	AccountID string `yaml:"account-id"`
	Verifier  string `yaml:"verifier"`
}

// readerAccount returns username's entry in the readers file at path.
func readerAccount(t *testing.T, path, username string) commentTestAccount {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Users []commentTestAccount `yaml:"users"`
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	for _, account := range file.Users {
		if account.Username == username {
			return account
		}
	}
	t.Fatalf("%s has no account %s:\n%s", path, username, data)
	return commentTestAccount{}
}
