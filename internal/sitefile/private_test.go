package sitefile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadPrivateYAML(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "accounts.yaml")
	type content struct {
		Name string `yaml:"name"`
		Age  int    `yaml:"age"`
	}
	if found, err := ReadPrivateYAML(path, "account", new(content)); found || err != nil {
		t.Errorf("a missing file: %v, %v", found, err)
	}
	for _, test := range []struct {
		text string
		mode os.FileMode
		want string // the error after the path, or empty
	}{
		{"# A comment.\nname: kris\n", 0o600, ""},
		{"name: kris\n", 0o400, ""},
		{"name: kris\n", 0o640, " must be a private regular file"},
		{"name: kris\n", 0o604, " must be a private regular file"},
		{"age: s3cret\n", 0o600, ": invalid account configuration"},
		{"s3cret: x\n", 0o600, ": invalid account configuration"},
		{"name: [s3cret\n", 0o600, ": invalid account configuration"},
		{"", 0o600, ": invalid account configuration"},
		{"name: kris\n---\nname: s3cret\n", 0o600, ": expected one account document"},
	} {
		_ = os.Remove(path)
		if err := os.WriteFile(path, []byte(test.text), test.mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, test.mode); err != nil { // Whatever the umask is.
			t.Fatal(err)
		}
		var got content
		found, err := ReadPrivateYAML(path, "account", &got)
		if test.want == "" {
			if !found || err != nil || got.Name != "kris" {
				t.Errorf("%q: %v, %v, %+v", test.text, found, err, got)
			}
		} else if found || err == nil || err.Error() != path+test.want {
			t.Errorf("%q with mode %v: %v, %v; want %q", test.text, test.mode, found, err, test.want)
		}
	}
	link := filepath.Join(dir, "link.yaml")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPrivateYAML(link, "account", new(content)); err == nil || !strings.HasSuffix(err.Error(), "must be a private regular file") {
		t.Errorf("a link: %v", err)
	}
}
