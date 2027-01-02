package tests

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/isotopp/gonn/internal/site"
)

// templateSite is a site made by gonn init once per test process, in a
// directory TestMain removes. On a file system with reflinks (XFS made
// with reflink=1, Btrfs), each test's site is a clone of it: the files
// share their blocks until a daemon writes to them. On one without (ext4,
// tmpfs), cloneTemplateSite reports false and each test runs gonn init;
// fallocate then reserves the 1.25 GiB of cycbuffs without writing them, except
// on tmpfs, where it takes memory (see controlTestBase).
var templateSite struct {
	once sync.Once
	dir  string
	err  error
}

// cloneTemplateSite makes site a clone of the template site, with a TLS
// key and certificate of its own, and reports whether it did. It reports
// false, having left siteDir empty, where the file system cannot clone,
// and the caller runs gonn init instead.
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
	cloned := false
	err := filepath.WalkDir(template, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(template, path)
		if err != nil || rel == "." {
			return err
		}
		target := filepath.Join(siteDir, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.Mkdir(target, info.Mode().Perm())
		}
		if err := cloneFile(path, target, info.Mode().Perm()); err != nil {
			return err
		}
		cloned = true
		return nil
	})
	if err != nil {
		if !cloned && cannotClone(err) {
			clearDir(t, siteDir)
			return false
		}
		t.Fatalf("clone the template site: %v", err)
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

// cloneFile makes target a reflink clone of source with the given mode.
func cloneFile(source, target string, mode fs.FileMode) (err error) {
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dst.Close()) }()
	return unix.IoctlFileClone(int(dst.Fd()), int(src.Fd()))
}

// cannotClone reports whether err says the file system has no reflinks,
// or that template and site are on different file systems.
func cannotClone(err error) bool {
	return errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EXDEV) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOTTY)
}

// clearDir removes what a failed clone left in dir, and keeps dir.
func clearDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			t.Fatal(err)
		}
	}
}
