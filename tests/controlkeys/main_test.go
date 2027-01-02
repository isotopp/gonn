package main

import (
	"encoding/binary"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/keysource/keysourcetest"
	"github.com/isotopp/gonn/internal/pgpcontrol"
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
		if err := refresh(t.Context(), serve(t, keys, more...), keysource.Keys(), directory, &out); err != nil {
			t.Fatal(err)
		}
		for _, key := range keysource.Keys() {
			state := want[key.File]
			if state == "" {
				state = want["others"]
			}
			if !strings.Contains(out.String(), key.File+": "+state+"; "+key.Fingerprint) {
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
	older := keysourcetest.WithoutLastUserID(t, keys["de.asc"])
	if err := os.WriteFile(filepath.Join(directory, "de.asc"), older.Armor(), 0o644); err != nil {
		t.Fatal(err)
	}
	run(map[string]string{"others": "unchanged", "de.asc": "changed, the published copy has more"})
	// A second key beside the pinned one is no reason to stop.
	successor := keysourcetest.NewKey(t, "nl.newsgroups", 2048)
	if out := run(map[string]string{"others": "unchanged"}, successor); !strings.Contains(out, "another key for nl.*: "+successor.Fingerprint) {
		t.Errorf("the second key is not in\n%s", out)
	}
}

// parsed returns the key in the packets.
func parsed(t *testing.T, packets ...[]byte) pgpcontrol.Key {
	t.Helper()
	key, err := pgpcontrol.ParseKeyFile(slices.Concat(packets...))
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// revokedKey returns a made key with its revocation, and an older copy without it.
func revokedKey(t *testing.T) (revoked, valid pgpcontrol.Key) {
	t.Helper()
	data, err := os.ReadFile("../../internal/pgpcontrol/testdata/made/revoked.gpg")
	if err != nil {
		t.Fatal(err)
	}
	// The revocation is the second packet. Both have a length of one byte.
	key := 2 + int(data[1])
	revocation := 2 + int(data[key+1])
	revoked, valid = parsed(t, data), parsed(t, data[:key], data[key+revocation:])
	if !revoked.Revoked || valid.Revoked {
		t.Fatal("the made keys are no test")
	}
	return revoked, valid
}

// What the file has and what is published are joined, so that neither an old
// published copy nor an old file loses anything.
func TestRefreshJoinsTheCopies(t *testing.T) {
	t.Parallel()
	revoked, valid := revokedKey(t)
	made := keysource.Key{Hierarchy: "made.*", Fingerprint: revoked.Fingerprint, Algorithm: revoked.Algorithm, Bits: revoked.Bits,
		UserID: revoked.UserIDs[0], File: "made.asc", Address: keysource.ISC}
	var de keysource.Key
	for _, key := range keysource.Keys() {
		if key.File == "de.asc" {
			de = key
		}
	}
	newer := published(t)["de.asc"]
	older := keysourcetest.WithoutLastUserID(t, newer)
	// The key is the first packet, with a length of two bytes.
	other := parsed(t, newer.Data[:3+int(binary.BigEndian.Uint16(newer.Data[1:]))], newer.Data[len(older.Data):])
	unsigned := keysourcetest.WithUserID(t, newer, "not signed")
	const isRevoked = "Look at this: the key for made.* is revoked"
	for _, test := range []struct {
		name                  string
		key                   keysource.Key
		file, published, want pgpcontrol.Key
		says                  string
	}{
		{"a published revocation", made, valid, revoked, revoked, "changed, the published copy has more"},
		{"an old copy without the revocation", made, revoked, valid, revoked, "unchanged, the published copy lacks a part of it"},
		{"the same revocation", made, revoked, revoked, revoked, "unchanged"},
		{"a published user ID", de, older, newer, newer, "changed, the published copy has more"},
		{"an old copy without the user ID", de, newer, older, newer, "unchanged, the published copy lacks a part of it"},
		{"a user ID that the key has not signed", de, newer, unsigned, newer, "unchanged"},
		{"each has a part of its own", de, older, other, newer, "changed, the published copy has more, but lacks a part of it"},
		{"another key in the file", de, valid, newer, newer, "changed, the file had another key, " + valid.Fingerprint},
	} {
		directory := t.TempDir()
		path := filepath.Join(directory, test.key.File)
		// A comment shows whether a file without news is left as it is.
		before := strings.Replace(string(test.file.Armor()), "\n\n", "\nComment: as it was\n\n", 1)
		if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
			t.Fatal(err)
		}
		fetcher := keysourcetest.Serve(t, map[string]http.HandlerFunc{
			keysource.ISC: keysourcetest.Text(test.published), keysource.Dana: keysourcetest.Text(test.published)})
		var out strings.Builder
		if err := refresh(t.Context(), fetcher, []keysource.Key{test.key}, directory, &out); err != nil {
			t.Errorf("%s: %v", test.name, err)
			continue
		}
		want := before
		if strings.HasPrefix(test.says, "changed") {
			want = string(test.want.Armor())
		}
		if got := files(t, directory); len(got) != 1 || got[test.key.File] != want {
			t.Errorf("%s: the files are %q; want %q", test.name, got, want)
		}
		if !strings.Contains(out.String(), test.key.File+": "+test.says+"; "+test.want.Fingerprint) {
			t.Errorf("%s: %q is not in\n%s", test.name, test.says, out.String())
		}
		if strings.Contains(out.String(), isRevoked) != test.want.Revoked {
			t.Errorf("%s: revoked is %v, and the output is\n%s", test.name, test.want.Revoked, out.String())
		}
	}
}

// A file that cannot be read may have what the published copy lacks.
func TestRefreshKeepsAFileThatItCannotRead(t *testing.T) {
	t.Parallel()
	keys, directory := published(t), t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "us.asc"), []byte("no key"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := files(t, directory)
	var out strings.Builder
	err := refresh(t.Context(), serve(t, keys), keysource.Keys(), directory, &out)
	if err == nil || !strings.Contains(err.Error(), "us.asc: ") {
		t.Errorf("the error is %v", err)
	}
	if after := files(t, directory); !maps.Equal(after, before) {
		t.Error("files were written")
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
		err := refresh(t.Context(), serve(t, keys), keysource.Keys(), directory, &out)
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
