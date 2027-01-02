package tests

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/isotopp/gonn/internal/site"
)

// templateSite is a site made by gonn init once per test process, in a
// directory TestMain removes. gonn init preallocates 1.25 GiB of
// cycbuffs, which APFS writes out in full; with a hundred and more daemon
// tests, many of them at once, that is over 150 GiB of disk writes for
// buffers the tests barely touch. Cloning the template's files instead
// shares their blocks until a daemon writes to them.
var templateSite struct {
	once sync.Once
	dir  string
	err  error
}

// cloneTemplateSite makes site a clone of the template site, with a TLS
// key and certificate of its own, and reports whether it did. It reports
// false, having changed nothing, where the file system cannot clone, and
// the caller runs gonn init instead.
func cloneTemplateSite(t *testing.T, binary, siteDir string) bool {
	t.Helper()
	templateSite.once.Do(func() {
		templateSite.dir, templateSite.err = os.MkdirTemp("", "gonn-test-template-site-")
		if templateSite.err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
		defer cancel()
		output, err := exec.CommandContext(ctx, binary, "--site", filepath.Join(templateSite.dir, "site"), "init").CombinedOutput()
		if err != nil {
			templateSite.err = errors.Join(err, errors.New(string(output)))
		}
	})
	if templateSite.err != nil {
		t.Fatalf("gonn init of the template site: %v", templateSite.err)
	}
	template := filepath.Join(templateSite.dir, "site")
	entries, err := os.ReadDir(template)
	if err != nil {
		t.Fatal(err)
	}
	for i, entry := range entries {
		err := unix.Clonefile(filepath.Join(template, entry.Name()), filepath.Join(siteDir, entry.Name()), unix.CLONE_NOFOLLOW)
		if err == nil {
			continue
		}
		if i == 0 && (errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EXDEV)) {
			return false
		}
		t.Fatalf("clone the template site's %s: %v", entry.Name(), err)
	}
	cfg, err := site.Read(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := site.GenerateCertificate(siteDir, cfg.TLS); err != nil {
		t.Fatal(err)
	}
	return true
}
