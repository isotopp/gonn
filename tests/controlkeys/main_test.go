package main

import (
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gonn/internal/controlkeys"
	"gonn/internal/keysource"
	"gonn/internal/keysource/keysourcetest"
	"gonn/internal/pgpcontrol"
)

// files returns the contents of a directory by name.
func files(t *testing.T, directory string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			all[entry.Name()] = "directory"
			continue
		}
		data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		all[entry.Name()] = string(data)
	}
	return all
}

// published returns the keys that come with gonn, by file.
func published(t *testing.T) map[string]pgpcontrol.Key {
	t.Helper()
	all := map[string]pgpcontrol.Key{}
	for _, key := range keysource.Keys() {
		public, err := controlkeys.Embedded(key)
		if err != nil {
			t.Fatal(err)
		}
		all[key.File] = public
	}
	return all
}

// serve publishes the keys, each at its address.
func serve(t *testing.T, keys map[string]pgpcontrol.Key, more ...pgpcontrol.Key) keysource.Fetcher {
	t.Helper()
	at := map[string][]pgpcontrol.Key{keysource.ISC: more}
	for _, key := range keysource.Keys() {
		if public, ok := keys[key.File]; ok {
			at[key.Address] = append(at[key.Address], public)
		}
	}
	return keysourcetest.Serve(t, map[string]http.HandlerFunc{
		keysource.ISC: keysourcetest.Text(at[keysource.ISC]...), keysource.Dana: keysourcetest.Text(at[keysource.Dana]...)})
}

func TestRefreshWritesTheKeys(t *testing.T) {
	t.Parallel()
	keys, directory := published(t), t.TempDir()
	run := func(want map[string]string, more ...pgpcontrol.Key) string {
		t.Helper()
		var out strings.Builder
		if err := refresh(t.Context(), serve(t, keys, more...), directory, &out); err != nil {
			t.Fatal(err)
		}
		for _, key := range keysource.Keys() {
			state := want[key.File]
			if state == "" {
				state = want["others"]
			}
			if !strings.Contains(out.String(), key.File+": "+state+", "+key.Fingerprint) {
				t.Errorf("%s is not %s in\n%s", key.File, state, out.String())
			}
		}
		got := files(t, directory)
		for name, key := range keys {
			if got[name] != string(key.Armor()) {
				t.Errorf("%s has another key", name)
			}
		}
		if len(got) != len(keys) {
			t.Errorf("the files are %q", slices.Sorted(maps.Keys(got)))
		}
		return out.String()
	}
	run(map[string]string{"others": "new"})
	run(map[string]string{"others": "unchanged"})
	keys["fr.asc"] = keysourcetest.WithUserID(t, keys["fr.asc"], "fr.example")
	run(map[string]string{"others": "unchanged", "fr.asc": "changed"})
	// A second key beside the pinned one is no reason to stop.
	successor := keysourcetest.NewKey(t, "nl.newsgroups", 2048)
	if out := run(map[string]string{"others": "unchanged"}, successor); !strings.Contains(out, "another key for nl.*: "+successor.Fingerprint) {
		t.Errorf("the second key is not in\n%s", out)
	}
}

func TestRefreshWritesAllOrNothing(t *testing.T) {
	t.Parallel()
	successor := keysourcetest.NewKey(t, "us-control@lists.killfile.org", 2048)
	for _, test := range []struct {
		name   string
		change func(keys map[string]pgpcontrol.Key)
		want   []string
	}{
		{"another fingerprint", func(keys map[string]pgpcontrol.Key) { keys["us.asc"] = successor },
			[]string{"BB96EB2CCFD075C8E9DEC2C21DA29D87B73CAF1B, DSA 1024, for us.*", successor.Fingerprint + ", RSA 2048"}},
		{"another size", func(keys map[string]pgpcontrol.Key) {
			keys["nl.asc"] = keysourcetest.SameFingerprint(t, keys["nl.asc"])
		},
			[]string{"RSA 1024, for nl.*", "45200BD5A121EA7CEFB2956C25754D27, RSA 10"}},
		{"two missing", func(keys map[string]pgpcontrol.Key) { delete(keys, "at.asc"); delete(keys, "fr.asc") },
			[]string{"for at.*", "for fr.*", "what became of it"}},
		{"no source", func(keys map[string]pgpcontrol.Key) { delete(keys, "de.asc") },
			[]string{keysource.Dana + ": the answer has no key"}},
		{"a copy that is no use", func(keys map[string]pgpcontrol.Key) { keys["at.asc"] = keysourcetest.Unusable(t, keys["at.asc"]) },
			[]string{"for at.*, but gonn cannot use it"}},
	} {
		keys, directory := published(t), t.TempDir()
		// Other files show that nothing is written, also for the good keys.
		for name := range keys {
			if err := os.WriteFile(filepath.Join(directory, name), []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		before := files(t, directory)
		test.change(keys)
		var out strings.Builder
		err := refresh(t.Context(), serve(t, keys), directory, &out)
		if err == nil {
			t.Errorf("%s: no error", test.name)
			continue
		}
		for _, want := range test.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v; want %q", test.name, err, want)
			}
		}
		if after := files(t, directory); !maps.Equal(after, before) {
			t.Errorf("%s: files were written", test.name)
		}
	}
}

func TestAFailedWritePutsTheFilesBack(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	path := func(name string) string { return filepath.Join(directory, name) }
	if err := os.WriteFile(path("a.asc"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A directory in the place of the last file makes its rename fail.
	if err := os.MkdirAll(path("c.asc"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := files(t, directory)
	err := write([]change{{path("a.asc"), []byte("old"), []byte("new")}, {path("b.asc"), nil, []byte("new")}, {path("c.asc"), nil, []byte("new")}})
	if err == nil || errors.Is(err, errHalfDone) {
		t.Errorf("the error is %v", err)
	}
	if after := files(t, directory); !maps.Equal(after, before) {
		t.Errorf("the files are %v, before %v", after, before)
	}
}
