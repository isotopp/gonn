package main

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/site"
)

// The web gets names of files as the operator knows them, and not where the site is, the
// name of a file that gonn was about to put in place, or the types of the program.
func TestWordsForTheWebHaveNoPrivatePaths(t *testing.T) {
	t.Parallel()
	cfg := site.Config{}
	cfg.Paths.Storage = "/big/storage"
	s := &daemon{site: "/srv/news", cfg: cfg}
	for _, c := range []struct{ text, want string }{
		{"/srv/news/groups.yaml: yaml: line 7: wrong", "groups.yaml: yaml: line 7: wrong"},
		{"open /srv/news/nnrp/.motd.txt.tmp-3094165713: permission denied", "open nnrp/motd.txt: permission denied"},
		{"open /big/storage/default.cycbuff: input/output error", "open default.cycbuff: input/output error"},
		{"open /srv/news: permission denied", "open the site directory: permission denied"},
		{`"/srv/news" is closed`, `"the site directory" is closed`},
		{"/srv/newsletter/x is not ours", "/srv/newsletter/x is not ours"},
		{"/run/secrets/mail must be a private regular file", "mail must be a private regular file"},
		{"line 121: field nonsense not found in type struct { Version int \"yaml:\\\"version\\\"\" }\nline 122: field x not found in type site.Config",
			"line 121: field nonsense is not known\nline 122: field x is not known"},
		{"group \"a\" is not carried", "group \"a\" is not carried"},
	} {
		if got := s.withoutPaths(c.text); got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.text, got, c.want)
		}
	}

	// Only what is an error is changed in data: a setting may name a file.
	data := `{"settings":[{"key":"tls.key","value":"/srv/news/key.pem"}],"site_yaml_error":"/srv/news/site.yaml: \"x\" is wrong","entries":[{"details":"\"error\":\"/srv/news/a","error":"open /srv/news/a: denied"}]}`
	want := `{"settings":[{"key":"tls.key","value":"/srv/news/key.pem"}],"site_yaml_error":"site.yaml: \"x\" is wrong","entries":[{"details":"\"error\":\"/srv/news/a","error":"open a: denied"}]}`
	if got := string(s.errorsWithoutPaths([]byte(data))); got != want {
		t.Errorf("data:\ngot  %s\nwant %s", got, want)
	}
}

// The refusal that a real call gets, and the journal that the web reads.
func TestARefusalToTheWebHasNoPath(t *testing.T) {
	captureLog(t)
	dir := filepath.Join(t.TempDir(), "secret-place")
	s := &daemon{site: dir}
	err := &fs.PathError{Op: "open", Path: filepath.Join(dir, ".site.yaml.tmp-15"), Err: syscall.EACCES}
	refusal, ok := s.forWeb("config.set", err).(*control.Refusal)
	if !ok || refusal.Words != "the system does not let gonn use the file site.yaml" || !errors.Is(refusal, fs.ErrPermission) {
		t.Errorf("a closed file: %+v", refusal)
	}
	refusal, ok = s.forWeb("reload", errors.New(filepath.Join(dir, "site.yaml")+" has changes that are not loaded yet")).(*control.Refusal)
	if !ok || strings.Contains(refusal.Words, "secret-place") || !strings.HasPrefix(refusal.Words, "site.yaml has") {
		t.Errorf("a changed file: %+v", refusal)
	}
}
