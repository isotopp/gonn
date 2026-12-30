// Package tests holds tests that look at the gonn module from outside its
// packages.
package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// layer is one row of the layer table: the packages in it, by import path
// relative to the module, and whether they may import each other.
type layer struct {
	name     string
	packages []string
	// peers allows imports between packages of the same layer. Only the
	// leaf layer needs it; Go itself rules out cycles among them.
	peers bool
}

// layers is the layer order of ADR 0001
// (developer/done/2026-12-11-package-split/adr/0001-package-layering.md), from
// top to bottom. A package may import packages in lower layers only, and
// its own layer when peers is set. Every package of the module must be
// listed. Add each package here when it is extracted.
var layers = []layer{
	// Test-only packages and tools sit here, so nothing the daemon is built
	// from may import them.
	{name: "tests", packages: []string{"tests", "tests/controlkeys", "tests/formats", "tests/prefill", "internal/apirecord", "internal/articles/articlestest", "internal/docsource", "internal/keysource/keysourcetest", "internal/publicdocs", "internal/submission/submissiontest"}},
	{name: "cmd/gonn", packages: []string{"cmd/gonn"}},
	{name: "management", packages: []string{"internal/management"}},
	{name: "nntp and the web interfaces", packages: []string{"internal/adminapi", "internal/nntp", "internal/readerapi"}},
	{name: "reader", packages: []string{"internal/reader"}},
	{name: "spamdesk", packages: []string{"internal/spamdesk"}},
	{name: "admission", packages: []string{"internal/admission"}},
	{name: "outbound", packages: []string{"internal/outbound"}},
	{name: "storage", packages: []string{"internal/storage"}},
	{name: "site", packages: []string{"internal/site"}},
	{name: "peerflow", packages: []string{"internal/peerflow"}},
	{name: "leaf", peers: true, packages: []string{
		"internal/admins",
		"internal/admissionstate",
		"internal/article",
		"internal/articles",
		"internal/articletext",
		"internal/attention",
		"internal/checkgroups",
		"internal/control",
		"internal/controlkeys",
		"internal/counters",
		"internal/disksync",
		"internal/doctable",
		"internal/faults",
		"internal/gate",
		"internal/groups",
		"internal/handbooks",
		"internal/headerfile",
		"internal/headerfollow",
		"internal/journal",
		"internal/junklist",
		"internal/keysource",
		"internal/latency",
		"internal/legacyaddr",
		"internal/listen",
		"internal/loginguard",
		"internal/logtext",
		"internal/metadata",
		"internal/metrichistory",
		"internal/moderators",
		"internal/nntpwire",
		"internal/password",
		"internal/pebblefs",
		"internal/peerqueue",
		"internal/peers",
		"internal/pgpcontrol",
		"internal/postlimit",
		"internal/process",
		"internal/proposals",
		"internal/searchlimit",
		"internal/sitefile",
		"internal/spamfilter",
		"internal/spamhits",
		"internal/spamrules",
		"internal/spamstats",
		"internal/spool",
		"internal/submission",
		"internal/syncround",
		"internal/threads",
		"internal/unknowngroups",
		"internal/userdb",
		"internal/walsync",
		"internal/webapi",
		"internal/weblogin",
		"internal/webserver",
		"internal/withdrawal",
		"internal/writebatch",
		"docs",
		"web",
	}},
}

// pebblePackages are the only ones that may import Pebble: nothing outside the
// article store may depend on its types (the article-store epic).
var pebblePackages = []string{"internal/articles", "internal/pebblefs"}

// listedPackage is the part of `go list -json` output the test reads.
type listedPackage struct {
	ImportPath string
	Imports    []string
	Module     *struct {
		Path string
		Main bool
	}
}

// TestLayering checks every import between packages of the module against
// the layer table, and that only the article store imports Pebble. Test-only
// imports are not checked.
func TestLayering(t *testing.T) {
	t.Parallel()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("find the go command: %v", err)
	}
	out, err := exec.Command(goTool, "env", "GOMOD").Output()
	if err != nil {
		t.Fatalf("go env GOMOD: %v", err)
	}
	gomod := strings.TrimSpace(string(out))
	if gomod == "" || gomod == "/dev/null" {
		t.Fatalf("go env GOMOD: not inside a module")
	}

	list := exec.Command(goTool, "list", "-mod=vendor", "-deps", "-json", "./...")
	list.Dir = filepath.Dir(gomod)
	var stderr bytes.Buffer
	list.Stderr = &stderr
	out, err = list.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}

	var pkgs []listedPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listedPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}

	module := ""
	for _, p := range pkgs {
		if p.Module != nil && p.Module.Main {
			module = p.Module.Path
			break
		}
	}
	if module == "" {
		t.Fatal("go list: found no package of the main module")
	}

	level := map[string]int{}
	for i, l := range layers {
		for _, rel := range l.packages {
			level[module+"/"+rel] = i
		}
	}
	inModule := func(path string) bool {
		return path == module || strings.HasPrefix(path, module+"/")
	}

	var problems []string
	for _, p := range pkgs {
		if !inModule(p.ImportPath) {
			continue
		}
		from, ok := level[p.ImportPath]
		if !ok {
			problems = append(problems, p.ImportPath+" is not in the layer table")
			continue
		}
		for _, imp := range p.Imports {
			if strings.HasPrefix(imp, "github.com/cockroachdb/pebble") &&
				!slices.Contains(pebblePackages, strings.TrimPrefix(p.ImportPath, module+"/")) {
				problems = append(problems, p.ImportPath+" imports "+imp+", which only the article store may")
			}
			if !inModule(imp) {
				continue
			}
			to, ok := level[imp]
			if !ok {
				continue // reported when the imported package itself is checked
			}
			if to > from || (to == from && layers[from].peers) {
				continue
			}
			problems = append(problems, p.ImportPath+" (layer "+layers[from].name+") imports "+
				imp+" (layer "+layers[to].name+"), which is not lower")
		}
	}
	sort.Strings(problems)
	for _, problem := range problems {
		t.Error(problem)
	}
}
