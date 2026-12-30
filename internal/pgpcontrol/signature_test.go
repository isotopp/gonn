package pgpcontrol

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// packed returns a packet in the old format, with a length of two bytes.
func packed(tag byte, body ...byte) []byte {
	return append([]byte{0x80 | tag<<2 | 1, byte(len(body) >> 8), byte(len(body))}, body...)
}

// signed3 and signed4 are the contents of a signature of version 3 and of
// version 4, with the last of their fields given.
func signed3(class, algorithm byte, numbers ...byte) []byte {
	return append([]byte{3, 5, class, 0x6a, 0x33, 0x83, 0x15, 1, 2, 3, 4, 5, 6, 7, 8, algorithm, 1, 0xeb, 0x68}, numbers...)
}

func signed4(signed, unsigned []byte, numbers ...byte) []byte {
	body := append([]byte{4, 0, 1, 8, 0, byte(len(signed))}, signed...)
	body = append(append(body, 0, byte(len(unsigned))), unsigned...)
	return append(append(body, 0xeb, 0x68), numbers...)
}

// Only one complete signature of a text gets to the program.
func TestOnlyASignatureGetsToTheProgram(t *testing.T) {
	number := []byte{0, 9, 1, 0xff}
	issuer := []byte{9, 16, 1, 2, 3, 4, 5, 6, 7, 8}
	other := []byte{9, 16, 8, 7, 6, 5, 4, 3, 2, 1}
	created := []byte{5, 2, 0x6a, 0x33, 0x83, 0x15}
	good := signed3(1, algorithmRSA, number...)
	short := func(data []byte) []byte { return data[:len(data)-1] }
	join := func(parts ...[]byte) []byte { return slices.Concat(parts...) }
	for _, test := range []struct {
		name string
		data []byte
		want string // The key ID, or a part of the error.
	}{
		{"version 3", packed(2, good...), "0102030405060708"},
		{"new format", append([]byte{0xc2, byte(len(good))}, good...), "0102030405060708"},
		{"new format, long length", append([]byte{0xc2, 0xff, 0, 0, 0, byte(len(good))}, good...), "0102030405060708"},
		{"version 4", packed(2, signed4(join(created, issuer), other, number...)...), "0102030405060708"},
		{"version 4, ID not signed", packed(2, signed4(created, issuer, number...)...), "0102030405060708"},
		{"version 4, critical ID", packed(2, signed4([]byte{9, 0x90, 1, 2, 3, 4, 5, 6, 7, 8}, nil, number...)...), "0102030405060708"},
		{"version 4, without ID", packed(2, signed4(created, nil, number...)...), "0000000000000000"},
		{"DSA", packed(2, signed3(0, algorithmDSA, join(number, number)...)...), "0102030405060708"},

		{"nothing", nil, "no signature"},
		{"no packet", []byte("hello"), "no complete packet"},
		{"cut short", short(packed(2, good...)), "no complete packet"},
		{"indeterminate length", append([]byte{0x8b}, good...), "no complete packet"},
		{"partial length", append([]byte{0xc2, 0xe4}, good...), "no complete packet"},
		{"huge length", append([]byte{0xc2, 0xff, 0xff, 0xff, 0xff, 0xff}, good...), "no complete packet"},
		{"compressed", packed(8, 1, 2, 3), "packet of type 8"},
		{"compressed, partial length", []byte{0xc8, 0xe1, 1, 2}, "no complete packet"},
		{"marker", packed(10, 'P', 'G', 'P'), "packet of type 10"},
		{"one-pass signature", packed(4, 3, 1, 1, 1, 1, 2, 3, 4, 5, 6, 7, 8, 1), "packet of type 4"},
		{"two signatures", join(packed(2, good...), packed(2, good...)), "more than one"},
		{"followed by a compressed packet", join(packed(2, good...), packed(8, 1, 2, 3)), "more than one"},
		{"empty", packed(2), "malformed"},
		{"version 6", packed(2, 6, 1, 1, 1), "has the version 6"},
		{"version 3, short", packed(2, good[:18]...), "malformed"},
		{"version 3, more is signed", packed(2, append([]byte{3, 6}, good[2:]...)...), "malformed"},
		{"version 4, short", packed(2, 4, 0, 1), "malformed"},
		{"version 4, area longer than the packet", packed(2, 4, 0, 1, 8, 0xff, 0xff, 1, 2), "malformed"},
		{"version 4, second area longer", packed(2, 4, 0, 1, 8, 0, 0, 0, 9, 1, 2), "malformed"},
		{"version 4, empty subpacket", packed(2, signed4([]byte{0}, issuer, number...)...), "malformed"},
		{"version 4, subpacket too long", packed(2, signed4([]byte{9, 16, 1}, issuer, number...)...), "malformed"},
		{"version 4, subpacket of 4 GiB", packed(2, signed4([]byte{255, 255, 255, 255, 255, 16}, issuer, number...)...), "malformed"},
		{"version 4, subpacket length cut short", packed(2, signed4(issuer, []byte{192}, number...)...), "malformed"},
		{"version 4, short ID", packed(2, signed4([]byte{3, 16, 1, 2}, nil, number...)...), "malformed"},
		{"signature of a key", packed(2, signed3(0x10, algorithmRSA, number...)...), "class 10"},
		{"revocation", packed(2, signed3(0x20, algorithmRSA, number...)...), "class 20"},
		{"no number", packed(2, signed3(1, algorithmRSA)...), "malformed"},
		{"number too long", packed(2, signed3(1, algorithmRSA, 0xff, 0xff, 1)...), "malformed"},
		{"number cut short", packed(2, signed3(1, algorithmRSA, 0, 17, 1, 1)...), "malformed"},
		{"DSA with one number", packed(2, signed3(1, algorithmDSA, number...)...), "malformed"},
		{"RSA with two", packed(2, signed3(1, algorithmRSA, join(number, number)...)...), "malformed"},
		{"EdDSA", packed(2, signed3(1, 22, 1, 2, 3)...), "not of RSA or DSA"},
	} {
		sig, err := readSignaturePacket(test.data)
		id := sig.keyID
		if err == nil && id != test.want || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %q, %v; want %q", test.name, id, err, test.want)
		}
	}
}

// signedWith is the article small with another signature.
func signedWith(data []byte) []byte {
	encoded := base64.StdEncoding.EncodeToString(data)
	var lines strings.Builder
	for len(encoded) > armorLine {
		lines.WriteString(encoded[:armorLine] + "\r\n\t")
		encoded = encoded[armorLine:]
	}
	start, rest, _ := strings.Cut(small, "Sender\r\n\t")
	_, rest, _ = strings.Cut(rest, "\r\n\r\n")
	return []byte(start + "Sender\r\n\t" + lines.String() + encoded + "\r\n\t=" + base64.StdEncoding.EncodeToString(crc24(data)) + "\r\n\r\n" + rest)
}

// Look says what Check does, and Check does not run the program for it.
func TestLook(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"big8-newgroup": "FAFE7B550C18C8B7", "big8-newgroup-old-key": "C25D3AD3B88DA9C1",
		"de-newgroup": "7536EAB5D3033C99", "de-rmgroup": "7536EAB5D3033C99", "de-checkgroups": "7536EAB5D3033C99"} {
		if id, result, final := Look(article(t, name)); id != want || final {
			t.Errorf("%s: key %s, %+v, final %v; want key %s", name, id, result, final, want)
		}
	}
	program := Program{Path: "gonn-has-no-such-gpg"}
	for _, test := range []struct {
		raw  []byte
		want Outcome
	}{
		{signedWith(packed(8, 1, 2, 3)), Bad},
		{signedWith(packed(2, signed3(1, 22, 1)...)), UnknownKey},
		{[]byte(strings.Replace(small, "X-PGP-Sig:", "X-Sig:", 1)), Unsigned},
		{[]byte(strings.Replace(small, ",Date", "", 1)), Unchecked},
	} {
		_, look, final := Look(test.raw)
		if check := program.Check(t.Context(), emptyFile(t), test.raw); !final || look != check || look.Outcome != test.want || look.Reason == "" {
			t.Errorf("look %+v, final %v, check %+v; want %s", look, final, check, test.want)
		}
	}
}

func TestSigns(t *testing.T) {
	for name, want := range map[string]bool{"control": true, "Sender": true, "Content-Type": false} {
		if got := Signs([]byte(small), name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if Signs([]byte("Subject: x\r\n\r\n"), "Subject") {
		t.Error("an unsigned article signs a header")
	}
}

// A key that is past its date is good, unless it is revoked: GnuPG 1.4 does not
// say that itself. Only a revocation by the key counts.
func TestRevokedKeysPastTheirDate(t *testing.T) {
	t.Parallel()
	program := realProgram(t)
	made := func(name string) []byte { return testdata(t, filepath.Join("made", name)) }
	expired, revoked := made("expired.gpg"), made("expired-revoked.gpg")
	// The key is the first packet, and its revocation the second.
	_, _, key, err := nextPacket(revoked)
	if err != nil {
		t.Fatal(err)
	}
	_, _, size, err := nextPacket(revoked[key:])
	if err != nil {
		t.Fatal(err)
	}
	forged := bytes.Clone(revoked)
	forged[key+size-1] ^= 1
	_, _, lasting, _ := nextPacket(made("revoked.gpg"))
	_, _, foreign, _ := nextPacket(made("revoked.gpg")[lasting:])
	others := slices.Concat(expired[:key], made("revoked.gpg")[lasting:lasting+foreign], expired[key:])
	for _, test := range []struct {
		name, article string
		keyring       []byte
		want          Outcome
	}{
		{"expired", "primary", expired, Good},
		{"expired and revoked", "primary", revoked, Bad},
		{"expired, with a forged revocation", "primary", forged, Good},
		{"expired, with the revocation of another key", "primary", others, Good},
		{"revoked", "lasting", made("revoked.gpg"), Bad},
		{"subkey expired", "subkey", made("subkey-expired.gpg"), Good},
		{"subkey expired and revoked", "subkey", made("subkey-expired-revoked.gpg"), Bad},
	} {
		keyring := filepath.Join(t.TempDir(), "keys.gpg")
		if err := os.WriteFile(keyring, test.keyring, 0o600); err != nil {
			t.Fatal(err)
		}
		// What gonn keeps of the key is enough.
		keys, err := ParseKeyring(test.keyring)
		if err != nil || len(keys) != 1 || !bytes.Equal(keys[0].Data, test.keyring) {
			t.Fatalf("%s: %+v, %v", test.name, keys, err)
		}
		raw := article(t, "made/"+test.article)
		got := program.Check(t.Context(), keyring, raw)
		if got.Outcome != test.want || got.KeyExpired != (test.want == Good) || test.want == Bad && got.Reason != "the key is revoked" {
			t.Errorf("%s: %+v, want %s", test.name, got, test.want)
		}
		if id, _, _ := Look(raw); id != keys[0].ID && !slices.Contains(keys[0].SubkeyIDs, id) {
			t.Errorf("%s: signed by %s, which is not in %s, %s", test.name, id, keys[0].ID, keys[0].SubkeyIDs)
		}
	}
}

func TestReadKeyStates(t *testing.T) {
	const a, b, c, d = "AA", "BB", "CC", "DD"
	fpr := func(id string) string { return "fpr:::::::::" + id + ":\n" }
	got := readKeyStates("tru:t:0:0:0:0:0:0\n[GNUPG:] KEYEXPIRED 100\n" +
		"pub:e:1024:1:1:50:100:::::sc:\n" + fpr(a) + "sub:r:1024:1:2:50:100:::::s:\n" + fpr(b) +
		"pub:r:1024:1:3:50::::::sc:\n" + fpr(c) + "sub:e:1024:1:4:50:100:::::s:\n" + fpr(d))
	end := time.Unix(100, 0).UTC()
	want := map[string]KeyState{a: {Expires: end}, b: {Revoked: true, Expires: end}, c: {Revoked: true}, d: {Revoked: true, Expires: end}}
	if len(got) != len(want) {
		t.Errorf("states %+v", got)
	}
	for id, state := range want {
		if got[id] != state {
			t.Errorf("%s: %+v, want %+v", id, got[id], state)
		}
	}
}
