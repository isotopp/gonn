package site

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/sitefile"

	"go.yaml.in/yaml/v3"
)

// commentedKey matches a commented-out key line, such as "# login:" or
// "  # outbound-window: 256", and not a description.
var commentedKey = regexp.MustCompile(`^(\s*)# (\s*[a-z][a-z-]*:(?: .*)?)$`)

// uncomment turns every commented-out key in text into a key, as an
// operator taking every default would.
func uncomment(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if m := commentedKey.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + m[2]
		}
	}
	return strings.Join(lines, "\n")
}

// flatKeys returns the dotted key and scalar text of every leaf of a YAML
// mapping.
func flatKeys(t *testing.T, text string) map[string]string {
	t.Helper()
	var root map[string]any
	if err := yaml.Unmarshal([]byte(text), &root); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	keys := map[string]string{}
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		for key, value := range m {
			if child, ok := value.(map[string]any); ok {
				walk(prefix+key+".", child)
				continue
			}
			if value == nil {
				keys[prefix+key] = ""
				continue
			}
			var node yaml.Node
			if err := node.Encode(value); err != nil {
				t.Fatal(err)
			}
			keys[prefix+key] = node.Value
		}
	}
	walk("", root)
	return keys
}

// commentLines returns the comment lines of text, in order.
func commentLines(text string) []string {
	var comments []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			comments = append(comments, line)
		}
	}
	return comments
}

func initSiteYAML(t *testing.T) (dir, text string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "site")
	if err := Init(dir, "", "", ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		t.Fatal(err)
	}
	return dir, string(data)
}

// The site.yaml of a new site shows every table setting init does not set
// as a commented-out key with its default, under its section, after a
// comment with its description (decision 5 of the operator-interface user
// stories). Taking every commented default changes no effective value.
func TestInitWritesEveryOtherSettingAsACommentedDefault(t *testing.T) {
	dir, text := initSiteYAML(t)

	cfg, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := defaultConfig(); !reflect.DeepEqual(cfg, want) {
		t.Fatalf("Read after Init = %+v; want %+v", cfg, want)
	}

	written := flatKeys(t, text)
	all := uncomment(text)
	uncommented := flatKeys(t, all)
	lines := strings.Split(text, "\n")
	for _, setting := range Settings() {
		if _, ok := written[setting.Key]; ok {
			continue
		}
		value, ok := uncommented[setting.Key]
		if !ok {
			t.Errorf("site.yaml does not name %s:\n%s", setting.Key, text)
			continue
		}
		if value != setting.Default {
			t.Errorf("site.yaml gives %s the default %q; want %q", setting.Key, value, setting.Default)
		}
		name := setting.Key[strings.LastIndex(setting.Key, ".")+1:]
		described := false
		for i := 1; i < len(lines); i++ {
			if m := commentedKey.FindStringSubmatch(lines[i]); m != nil && strings.HasPrefix(strings.TrimSpace(m[2]), name+":") {
				described = described || strings.HasSuffix(lines[i-1], "# "+setting.Description)
			}
		}
		if !described {
			t.Errorf("site.yaml does not describe %s above its commented line:\n%s", setting.Key, text)
		}
	}

	path := filepath.Join(t.TempDir(), File)
	if err := os.WriteFile(path, []byte(all), 0600); err != nil {
		t.Fatal(err)
	}
	every, err := Read(filepath.Dir(path))
	if err != nil {
		t.Fatalf("site.yaml with every default taken: %v\n%s", err, all)
	}
	runtime, err := RuntimeFrom(every, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Compare effective values: a default given in the file may be held
	// as itself, where an absent key leaves the zero that selects it.
	want := defaultRuntime()
	for _, setting := range runtimeTable {
		if got, wantValue := setting.Value(runtime), setting.Value(want); !reflect.DeepEqual(got, wantValue) {
			t.Errorf("%s with every default taken = %v; want %v", setting.Key, got, wantValue)
		}
	}
	file := every
	file.Concurrency, file.Sync, file.Disk, file.Controls, file.Login = ConcurrencySettings{}, SyncSettings{}, DiskSettings{}, cfg.Controls, LoginSettings{}
	file.Metadata, file.Web.LoginWait, file.Web.MaxConnectionsPerAddress, file.Mail = MetadataSettings{}, 0, 0, MailSettings{}
	file.Reader.MaxSessionsPerAccount = 0
	file.Transit.OutboundWindow, file.Metrics.StorageInterval = "", ""
	if !reflect.DeepEqual(file, cfg) {
		t.Errorf("site configuration with every default taken = %+v; want %+v", file, cfg)
	}
}

// A save of the new site.yaml, such as config set, keeps the commented
// defaults, a section commented out as a whole included, when it sets one
// of them.
func TestTheCommentedDefaultsSurviveASave(t *testing.T) {
	dir, text := initSiteYAML(t)
	cfg, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MailComplaintsTo = "abuse@example.net"
	cfg.Metrics.TokenFile = "metrics.token"
	cfg.Login.Window = "5m"
	path := filepath.Join(dir, File)
	if err := sitefile.UpdateYAML(path, cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(commentLines(text)) == 0 {
		t.Fatalf("Init wrote no comments:\n%s", text)
	}
	if got, want := commentLines(string(data)), commentLines(text); !reflect.DeepEqual(got, want) {
		t.Errorf("after a save, the comments are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	saved, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved != cfg {
		t.Errorf("after a save, Read = %+v; want %+v", saved, cfg)
	}

	if err := sitefile.UpdateYAML(path, cfg); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(data) {
		t.Errorf("a second save of the same values changed site.yaml from\n%s\nto\n%s", data, again)
	}
}
