package pgpcontrol

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestParseKeyBlocks(t *testing.T) {
	t.Parallel()
	big8, de := parsed(t, "big8.asc"), parsed(t, "de.asc")
	first, second := string(big8.Armor()), string(de.Armor())
	const end = "-----END PGP PUBLIC KEY BLOCK-----\n"
	other := string(Key{Data: packet(tagPublicKey, []byte{4, 0, 0, 0, 1, 22, 0})}.Armor())
	for _, test := range []struct {
		name, text string
		keys       []string
		refused    []string
	}{
		{"nothing", "", nil, nil},
		{"only prose", "No keys here.\n", nil, nil},
		{"prose around", "The Big 8\n\n" + first + "\n ____\n\n  DE\n" + second + "The end", []string{big8Key, deKey}, nil},
		{"line ends of Windows", strings.ReplaceAll(first+second, "\n", "\r\n"), []string{big8Key, deKey}, nil},
		{"the same key twice", first + first, []string{big8Key, big8Key}, nil},
		{"two keys in one block", string(Key{Data: slices.Concat(big8.Data, de.Data)}.Armor()), []string{big8Key, deKey}, nil},
		{"unknown algorithm", other + second, []string{deKey}, []string{"line 1: it has a key with algorithm 22"}},
		{"damaged", first + strings.Replace(second, "mQ", "mR", 1), []string{big8Key}, []string{"its armor is damaged"}},
		{"no end", strings.TrimSuffix(first, end) + second, []string{deKey}, []string{"its armor"}},
		{"cut short", first + strings.TrimSuffix(second, end), []string{big8Key}, []string{"its armor has no end"}},
		{"secret key", "-----BEGIN PGP PRIVATE KEY BLOCK-----\n" + second, []string{deKey}, []string{ErrSecretKey.Error()}},
	} {
		keys, refused := ParseKeyBlocks([]byte(test.text))
		var got []string
		for _, key := range keys {
			got = append(got, key.Fingerprint)
		}
		if !slices.Equal(got, test.keys) {
			t.Errorf("%s: keys %q, want %q", test.name, got, test.keys)
		}
		if len(refused) != len(test.refused) {
			t.Errorf("%s: refused %v, want %q", test.name, refused, test.refused)
			continue
		}
		for i, err := range refused {
			if !strings.Contains(err.Error(), test.refused[i]) {
				t.Errorf("%s: refused %v, want %q", test.name, err, test.refused[i])
			}
		}
	}
}

func TestArmorIsReadAgain(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"big8.asc", "de.asc"} {
		key := parsed(t, name)
		text := key.Armor()
		again, err := ParseKeyFile(text)
		if err != nil || !bytes.Equal(again.Data, key.Data) {
			t.Errorf("%s: %v, or another key", name, err)
		}
		for line := range strings.Lines(string(text)) {
			if len(line) > 65 {
				t.Errorf("%s: a line of %d characters", name, len(line)-1)
			}
		}
	}
}
