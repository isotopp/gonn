package pgpcontrol

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func parsed(t *testing.T, name string) Key {
	t.Helper()
	key, err := ParseKeyFile(testdata(t, name))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return key
}

func TestParseKeyFile(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]Key{
		"big8.asc": {Fingerprint: big8Key, ID: "FAFE7B550C18C8B7", Type: "RSA 4096", UserIDs: []string{"news.announce.newgroups"},
			Created: time.Date(2021, 3, 14, 0, 0, 0, 0, time.UTC)},
		"de.asc": {Fingerprint: deKey, ID: "7536EAB5D3033C99", Type: "RSA 1024", UserIDs: []string{"de.admin.news.announce", "<moderator@dana.de>"},
			Created: time.Date(1996, 5, 18, 0, 0, 0, 0, time.UTC)},
	} {
		got := parsed(t, name)
		if got.Fingerprint != want.Fingerprint || got.ID != want.ID || got.Type != want.Type || !slices.Equal(got.UserIDs, want.UserIDs) ||
			got.Created.Format(time.DateOnly) != want.Created.Format(time.DateOnly) {
			t.Errorf("%s: %s %s %s %s %q", name, got.Fingerprint, got.ID, got.Type, got.Created, got.UserIDs)
		}
		for form, file := range map[string][]byte{
			"not armored":     got.Data,
			"with CRLF":       bytes.ReplaceAll(testdata(t, name), []byte("\n"), []byte("\r\n")),
			"with other text": append([]byte("The key of\n our hierarchy:\n\n"), testdata(t, name)...),
		} {
			again, err := ParseKeyFile(file)
			if err != nil || again.Fingerprint != got.Fingerprint || !bytes.Equal(again.Data, got.Data) {
				t.Errorf("%s %s: %s, %v", name, form, again.Fingerprint, err)
			}
		}
	}
}

// packet returns a packet with the header of the new format.
func packet(tag byte, body []byte) []byte {
	return append(binary.BigEndian.AppendUint32([]byte{0xc0 | tag, 0xff}, uint32(len(body))), body...)
}

// keyBody returns the contents of the public key packet that a key starts with.
func keyBody(t *testing.T, key Key) []byte {
	t.Helper()
	_, body, _, err := nextPacket(key.Data)
	if err != nil {
		t.Fatal(err)
	}
	return slices.Clone(body)
}

func armored(kind string, data []byte) string {
	return "-----BEGIN PGP " + kind + "-----\n\n" + base64.StdEncoding.EncodeToString(data) + "\n-----END PGP " + kind + "-----\n"
}

func TestParseKeyFileRefuses(t *testing.T) {
	t.Parallel()
	big8 := parsed(t, "big8.asc")
	asc := string(testdata(t, "de.asc"))
	body := keyBody(t, big8)
	changed := func(at int, value byte) []byte {
		other := slices.Clone(body)
		other[at] = value
		return other
	}
	name := packet(tagUserID, []byte("x"))
	for _, test := range []struct{ name, file, want string }{
		{"empty", "", "no public key"},
		{"text", "no key here\n", "no public key"},
		{"signature", string(testdata(t, "de-newgroup.sig")), "no public key"},
		{"two keys", asc + string(testdata(t, "big8.asc")), "2 keys"},
		{"the two are named", asc + string(testdata(t, "big8.asc")), deKey + " de.admin.news.announce, <moderator@dana.de>\n  " + big8Key},
		{"secret key", armored("PRIVATE KEY BLOCK", packet(tagSecretKey, body)), "secret key"},
		{"secret key called public", armored("PUBLIC KEY BLOCK", packet(tagSecretKey, body)), "secret key"},
		{"secret key without armor", string(packet(tagSecretKey, body)), "secret key"},
		{"secret subkey", string(big8.Data) + string(packet(tagSecretSubkey, body)), "secret key"},
		{"secret key after a public one", asc + armored("PRIVATE KEY BLOCK", nil), "secret key"},
		{"wrong checksum", strings.Replace(asc, "\n=X", "\n=Y", 1), "checksum"},
		{"no end", asc[:len(asc)-20], "no end"},
		{"cut short", string(big8.Data[:len(big8.Data)-1]), "cut short"},
		{"not base64", strings.Replace(asc, "mQCNA", "mQ!NA", 1), "damaged"},
		{"starts with a user ID", string(name) + string(big8.Data), "does not start"},
		{"no user ID", string(packet(tagPublicKey, body)), "no user ID"},
		{"long user ID", string(packet(tagPublicKey, body)) + string(packet(tagUserID, make([]byte, maxUserID+1))), "user ID of 2049 bytes"},
		{"message", string(packet(11, []byte("b"))), "type 11"},
		{"new version", string(packet(tagPublicKey, changed(0, 6))) + string(name), "version 6"},
		{"elliptic curve", string(packet(tagPublicKey, changed(5, 22))) + string(name), "algorithm 22"},
		{"wrong length of a number", string(packet(tagPublicKey, changed(7, 1))) + string(name), "damaged"},
		{"more than the key", string(packet(tagPublicKey, append(slices.Clone(body), 0))) + string(name), "more than its numbers"},
		{"packet without a length", "\x9b", "without a length"},
		{"too large", strings.Repeat("\n", MaxKeyBytes+1), "larger than 256 KiB"},
	} {
		got, err := ParseKeyFile([]byte(test.file))
		if err == nil || !strings.Contains(err.Error(), test.want) || got.Fingerprint != "" {
			t.Errorf("%s: %s, %v; want %q", test.name, got.Fingerprint, err, test.want)
		}
		if strings.Contains(test.want, "secret") && !errors.Is(err, ErrSecretKey) {
			t.Errorf("%s: %v is not ErrSecretKey", test.name, err)
		}
	}
}

func TestParseKeyring(t *testing.T) {
	t.Parallel()
	big8, de := parsed(t, "big8.asc"), parsed(t, "de.asc")
	joined := append(slices.Clone(de.Data), big8.Data...)
	keys, err := ParseKeyring(joined)
	if err != nil || len(keys) != 2 || !bytes.Equal(keys[0].Data, de.Data) || !bytes.Equal(keys[1].Data, big8.Data) {
		t.Fatalf("%d keys, %v", len(keys), err)
	}
	if keys, err = ParseKeyring(nil); err != nil || len(keys) != 0 {
		t.Errorf("an empty keyring: %d keys, %v", len(keys), err)
	}
	// GnuPG adds its trust to a keyring that it writes. A photo goes with its
	// signature, and the signature of a name after it stays.
	extra := slices.Concat(big8.Data, packet(tagTrust, []byte{0, 0}), packet(tagAttribute, []byte("photo")),
		packet(tagSignature, []byte("of the photo")), packet(tagTrust, []byte{0, 0}), packet(tagUserID, []byte("n")), packet(tagSignature, []byte("s")))
	want := slices.Concat(big8.Data, packet(tagUserID, []byte("n")), packet(tagSignature, []byte("s")))
	if keys, err = ParseKeyring(extra); err != nil || len(keys) != 1 || !bytes.Equal(keys[0].Data, want) {
		t.Errorf("a keyring of GnuPG: %d keys, %v", len(keys), err)
	}
}

func TestUserIDsAreSafeToPrint(t *testing.T) {
	t.Parallel()
	body := keyBody(t, parsed(t, "big8.asc"))
	for id, want := range map[string]string{
		"news.admin.münchen <a@example.net>": "news.admin.münchen <a@example.net>",
		"a\x1b[2J\r\nb\tc":                   "a?[2J??b?c",
		"a\u202eb\u200bc\u2028d":             "a?b?c?d",
		"M\xfcnchen":                         "M?nchen",
		strings.Repeat("ü", 101):             strings.Repeat("ü", 100) + "...",
	} {
		keys, err := ParseKeyring(append(packet(tagPublicKey, body), packet(tagUserID, []byte(id))...))
		if err != nil || len(keys) != 1 || !slices.Equal(keys[0].UserIDs, []string{want}) {
			t.Errorf("%q: %+v, %v; want %q", id, keys, err, want)
		}
	}
}

func FuzzParseKeyring(f *testing.F) {
	for _, name := range []string{"de.asc", "big8.asc"} {
		text, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		key, err := ParseKeyFile(text)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(key.Data)
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParseKeyFile(data)
		keys, err := ParseKeyring(data)
		if err != nil {
			return
		}
		for _, key := range keys {
			again, err := ParseKeyring(key.Data)
			if err != nil || len(again) != 1 || again[0].Fingerprint != key.Fingerprint || !bytes.Equal(again[0].Data, key.Data) {
				t.Fatalf("read again: %d keys, %v", len(again), err)
			}
		}
	})
}

func TestVersion(t *testing.T) {
	t.Parallel()
	for stdout, want := range map[string]string{
		"gpg (GnuPG) 1.4.23\nCopyright (C) 2015\n": "",
		"gpg (GnuPG) 2.5.24\nlibgcrypt 1.12.5\n":   "is GnuPG 2.5.24, and only GnuPG 1.4",
		"gpgv (GnuPG) 1.4.23\n":                    "is not GnuPG",
		"BusyBox v1.37\n":                          "is not GnuPG",
		"":                                         "is not GnuPG",
		"gpg (GnuPG) 1.40.0\n":                     "only GnuPG 1.4",
	} {
		program, _ := newStandIn(t, map[string]string{"stdout": stdout})
		version, err := program.Version(t.Context())
		if want == "" && (err != nil || version != "1.4.23") || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %q, %v; want %q", stdout, version, err, want)
		}
	}
	if _, err := (Program{Path: "gonn-has-no-such-gpg"}).Version(t.Context()); err == nil || !strings.Contains(err.Error(), "not found in $PATH") {
		t.Errorf("a missing program: %v", err)
	}
	failing, _ := newStandIn(t, map[string]string{"stdout": "gpg (GnuPG) 1.4.23\n", "exit": "x"})
	if _, err := failing.Version(t.Context()); err == nil {
		t.Error("a program that fails is taken")
	}
}

// writeKeyring joins data to a keyring as gonn does, without the program.
func writeKeyring(t *testing.T, data ...[]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "keys.gpg")
	if err := os.WriteFile(path, slices.Concat(data...), 0o400); err != nil {
		t.Fatal(err)
	}
	return path
}

// The packets of the key files, joined, are a keyring for the real program.
func TestRealProgramReadsOurKeyring(t *testing.T) {
	t.Parallel()
	program := realProgram(t)
	if version, err := program.Version(t.Context()); err != nil || !strings.HasPrefix(version, "1.4.") {
		t.Fatalf("version %q, %v", version, err)
	}
	big8, de := parsed(t, "big8.asc"), parsed(t, "de.asc")
	body := keyBody(t, big8)
	junk := slices.Concat(packet(tagPublicKey, body), packet(tagSignature, []byte("junk")), packet(tagUserID, []byte("x")), packet(tagSignature, nil))
	for _, test := range []struct {
		name    string
		keyring string
		article string
		want    Outcome
		key     string
	}{
		{"both, Big 8", writeKeyring(t, big8.Data, de.Data), "big8-newgroup", Good, big8Key},
		{"both, de", writeKeyring(t, big8.Data, de.Data), "de-checkgroups", Good, deKey},
		{"other order, Big 8", writeKeyring(t, de.Data, big8.Data), "big8-newgroup", Good, big8Key},
		{"both, old key", writeKeyring(t, big8.Data, de.Data), "big8-newgroup-old-key", UnknownKey, ""},
		{"only de, Big 8", writeKeyring(t, de.Data), "big8-newgroup", UnknownKey, ""},
		{"empty", writeKeyring(t), "de-newgroup", UnknownKey, ""},
		{"signatures that are junk", writeKeyring(t, junk, de.Data), "de-newgroup", Good, deKey},
		// A key file can hold a stranger's key as a subkey of a genuine one.
		// The genuine key has not signed it, so it must not count.
		{"planted subkey", writeKeyring(t, de.Data, packet(tagPublicSubkey, body)), "big8-newgroup", Unchecked, ""},
	} {
		start := time.Now()
		got := program.Check(t.Context(), test.keyring, article(t, test.article))
		t.Logf("%-25s %s %s %s (%s)", test.name, got.Outcome, got.Fingerprint, got.Reason, time.Since(start).Round(100*time.Microsecond))
		if got.Outcome != test.want || got.Fingerprint != test.key {
			t.Errorf("%s: %+v, want %s", test.name, got, test.want)
		}
	}
}
