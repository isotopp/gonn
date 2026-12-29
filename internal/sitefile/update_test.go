package sitefile

import (
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

type updateListener struct {
	Address string `yaml:"address"`
	Enabled bool   `yaml:"enabled"`
}

type updateSite struct {
	PathIdentity string         `yaml:"path-identity"`
	Transit      updateListener `yaml:"transit"`
	Metrics      updateListener `yaml:"metrics"`
}

// updateFile writes before to a site.yaml, updates it with value and
// returns the path.
func updateFile(t *testing.T, before string, value any) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "site.yaml")
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateYAML(path, value); err != nil {
		t.Fatal(err)
	}
	assertOnlyEntries(t, dir, "site.yaml")
	return path
}

func TestUpdateYAMLKeepsCommentsAroundAChangedKey(t *testing.T) {
	before := `# The site's configuration.

# The name in Path headers.
path-identity: news.example.net # set at install
# Peers connect here.
transit:
  # Before the address.
  address: 127.0.0.1:119 # beside the address
  # After the address.
  enabled: true
# Before metrics.
metrics:
  address: 127.0.0.1:9100
  enabled: false
# The end of the file.
`
	path := updateFile(t, before, updateSite{
		PathIdentity: "news.example.org",
		Transit:      updateListener{Address: "0.0.0.0:119", Enabled: true},
		Metrics:      updateListener{Address: "127.0.0.1:9100", Enabled: true},
	})
	assertContent(t, path, `# The site's configuration.

# The name in Path headers.
path-identity: news.example.org # set at install
# Peers connect here.
transit:
  # Before the address.
  address: 0.0.0.0:119 # beside the address
  # After the address.
  enabled: true
# Before metrics.
metrics:
  address: 127.0.0.1:9100
  enabled: true
# The end of the file.
`)
}

func TestUpdateYAMLKeepsTheFilesKeyOrder(t *testing.T) {
	before := `metrics:
  enabled: false
  address: 127.0.0.1:9100
transit:
  address: 127.0.0.1:119
  enabled: true
path-identity: news.example.net
`
	path := updateFile(t, before, updateSite{
		PathIdentity: "news.example.net",
		Transit:      updateListener{Address: "127.0.0.1:119", Enabled: true},
		Metrics:      updateListener{Address: "127.0.0.1:9100", Enabled: true},
	})
	assertContent(t, path, `metrics:
  enabled: true
  address: 127.0.0.1:9100
transit:
  address: 127.0.0.1:119
  enabled: true
path-identity: news.example.net
`)
}

func TestUpdateYAMLAppendsAddedKeysAndDropsRemovedKeysWithTheirComments(t *testing.T) {
	before := `# Kept.
path-identity: news.example.net # kept beside
# Removed with its key.
retired: yes # removed beside
transit:
  address: 127.0.0.1:119
`
	path := updateFile(t, before, map[string]any{
		"path-identity": "news.example.net",
		"transit":       map[string]any{"address": "127.0.0.1:119", "enabled": true},
		"metrics":       map[string]any{"enabled": false},
	})
	assertContent(t, path, `# Kept.
path-identity: news.example.net # kept beside
transit:
  address: 127.0.0.1:119
  enabled: true
metrics:
  enabled: false
`)
}

type updateRule struct {
	Name string `yaml:"name"`
	Size string `yaml:"size"`
}

type updateRules struct {
	Buffers []updateRule `yaml:"buffers"`
}

func TestUpdateYAMLMatchesListItemsByName(t *testing.T) {
	before := `buffers:
  # The first buffer.
  - name: one
    size: 1 GiB # grown later
  # Removed with its item.
  - name: two
    size: 2 GiB
  # The third buffer.
  - name: three
    size: 3 GiB # beside three
`
	path := updateFile(t, before, updateRules{Buffers: []updateRule{
		{Name: "three", Size: "3 GiB"},
		{Name: "one", Size: "4 GiB"},
		{Name: "four", Size: "4 GiB"},
	}})
	assertContent(t, path, `buffers:
  # The third buffer.
  - name: three
    size: 3 GiB # beside three
  # The first buffer.
  - name: one
    size: 4 GiB # grown later
  - name: four
    size: 4 GiB
`)
}

func TestUpdateYAMLMatchesListItemsWithoutNamesByPosition(t *testing.T) {
	before := `groups:
  - comp.lang.go # first
  - news.software.nntp # second
  - alt.test # dropped
`
	path := updateFile(t, before, map[string][]string{
		"groups": {"comp.lang.go", "news.admin.peering"},
	})
	assertContent(t, path, `groups:
  - comp.lang.go # first
  - news.admin.peering # second
`)
}

func TestUpdateYAMLWritesAMissingOrEmptyFileAsReplaceYAML(t *testing.T) {
	value := updateRule{Name: "default", Size: "64 MiB"}
	const want = "name: default\nsize: 64 MiB\n"

	dir := t.TempDir()
	path := filepath.Join(dir, "storage.yaml")
	if err := UpdateYAML(path, value); err != nil {
		t.Fatal(err)
	}
	assertContent(t, path, want)
	assertOnlyEntries(t, dir, "storage.yaml")

	for _, empty := range []string{"", "\n\n"} {
		assertContent(t, updateFile(t, empty, value), want)
	}
}

func TestUpdateYAMLKeepsTheCommentsOfAFileWithNoValues(t *testing.T) {
	path := updateFile(t, "# Buffers are added by gonn.\n", updateRule{Name: "default", Size: "64 MiB"})
	assertContent(t, path, "# Buffers are added by gonn.\nname: default\nsize: 64 MiB\n")
}

func TestUpdateYAMLRefusesAFileThatDoesNotParse(t *testing.T) {
	for name, before := range map[string]string{
		"invalid":   "transit: [unclosed\n",
		"documents": "a: 1\n---\nb: 2\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "site.yaml")
			if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := UpdateYAML(path, updateRule{Name: "default"}); err == nil {
				t.Fatal("UpdateYAML overwrote a file it could not parse")
			}
			assertContent(t, path, before)
			assertOnlyEntries(t, dir, "site.yaml")
		})
	}
}

func TestStageUpdateYAMLChangesNothingUntilPublished(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "allowed.yaml")
	before := "# Allowed groups.\ngroups:\n  - comp.* # all of comp\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	value := map[string][]string{"groups": {"news.*"}}
	staged, err := StageUpdateYAML(path, value)
	if err != nil {
		t.Fatal(err)
	}
	assertContent(t, path, before)
	staged.Discard()
	assertContent(t, path, before)
	assertOnlyEntries(t, dir, "allowed.yaml")

	staged, err = StageUpdateYAML(path, value)
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Discard()
	if err := staged.Publish(); err != nil {
		t.Fatal(err)
	}
	assertContent(t, path, "# Allowed groups.\ngroups:\n  - news.* # all of comp\n")
	assertOnlyEntries(t, dir, "allowed.yaml")
}

// TestUpdateYAMLWritesTwoSpaceIndentation re-indents a four-space file
// and keeps its comments.
func TestUpdateYAMLWritesTwoSpaceIndentation(t *testing.T) {
	before := `metrics:
    address: 127.0.0.1:9100 # local only
    enabled: false
buffers:
    # The first buffer.
    - name: one
      size: 1 GiB
`
	path := updateFile(t, before, struct {
		Metrics updateListener `yaml:"metrics"`
		Buffers []updateRule   `yaml:"buffers"`
	}{
		Metrics: updateListener{Address: "127.0.0.1:9100", Enabled: true},
		Buffers: []updateRule{{Name: "one", Size: "2 GiB"}, {Name: "two", Size: "1 GiB"}},
	})
	assertContent(t, path, `metrics:
  address: 127.0.0.1:9100 # local only
  enabled: true
buffers:
  # The first buffer.
  - name: one
    size: 2 GiB
  - name: two
    size: 1 GiB
`)
}

type updateAccount struct {
	Username string `yaml:"username"`
	Verifier string `yaml:"verifier"`
}

type updateAccounts struct {
	Users []updateAccount `yaml:"users"`
}

// TestUpdateYAMLMatchesListItemsByUsername keeps each account's comments
// with the account when one is added before it, and replaces a changed
// verifier rather than keeping the old one.
func TestUpdateYAMLMatchesListItemsByUsername(t *testing.T) {
	before := `users:
  # Bob reads at home.
  - username: bob
    verifier: old-hash # rotated yearly
`
	path := updateFile(t, before, updateAccounts{Users: []updateAccount{
		{Username: "alice", Verifier: "alice-hash"},
		{Username: "bob", Verifier: "new-hash"},
	}})
	assertContent(t, path, `users:
  - username: alice
    verifier: alice-hash
  # Bob reads at home.
  - username: bob
    verifier: new-hash # rotated yearly
`)
}

func TestUpdateYAMLAddsKeysToAnEmptyMappingWithTheirComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.yaml")
	if err := os.WriteFile(path, []byte("# mine\nkeys: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const next = "keys:\n  # first\n  a:\n    b: 1\n"
	var value yaml.Node
	if err := yaml.Unmarshal([]byte(next), &value); err != nil {
		t.Fatal(err)
	}
	if err := UpdateYAML(path, value.Content[0]); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "# mine\n"+next {
		t.Errorf("updated file, %v:\n%s", err, got)
	}
}
