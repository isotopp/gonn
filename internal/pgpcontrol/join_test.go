package pgpcontrol

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// without returns the key without those of its packets that drop is true for.
func without(t *testing.T, key Key, drop func(tag int, body []byte) bool) Key {
	t.Helper()
	var left []byte
	for data := key.Data; len(data) > 0; {
		tag, body, size, err := nextPacket(data)
		if err != nil {
			t.Fatal(err)
		}
		if !drop(tag, body) {
			left = append(left, data[:size]...)
		}
		data = data[size:]
	}
	keys, err := ParseKeyring(left)
	if err != nil || len(keys) != 1 {
		t.Fatalf("%d keys, %v", len(keys), err)
	}
	if bytes.Equal(keys[0].Data, key.Data) {
		t.Fatal("nothing was dropped")
	}
	return keys[0]
}

func joined(t *testing.T, key, other Key) Key {
	t.Helper()
	got, err := key.Join(other)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Whatever one of two copies lacks, the other brings, and an old copy takes
// nothing away.
func TestJoin(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, file string
		drop       func(tag int, body []byte) bool
		lost       func(whole, part Key) bool
	}{
		{"revocation", "made/expired-revoked.gpg", func(tag int, body []byte) bool {
			sig, err := parseSignaturePacket(body)
			return tag == tagSignature && err == nil && sig.class == classRevocation
		}, func(whole, part Key) bool { return whole.Revoked && !part.Revoked }},
		{"subkey", "made/subkey-expired.gpg", func(tag int, body []byte) bool {
			sig, err := parseSignaturePacket(body)
			return tag == tagPublicSubkey || tag == tagSignature && err == nil && sig.class == classBinding
		}, func(whole, part Key) bool { return len(whole.SubkeyIDs) == 1 && len(part.SubkeyIDs) == 0 }},
	} {
		whole := keysIn(t, test.file)[0]
		part := without(t, whole, test.drop)
		if !test.lost(whole, part) {
			t.Fatalf("%s: the part is no test", test.name)
		}
		if got := joined(t, part, whole); test.lost(whole, got) || got.Revoked != whole.Revoked || !slices.Equal(got.SubkeyIDs, whole.SubkeyIDs) {
			t.Errorf("%s: the joined key lacks it", test.name)
		}
		for _, other := range []Key{part, whole} {
			if got := joined(t, whole, other); !bytes.Equal(got.Data, whole.Data) {
				t.Errorf("%s: a copy with nothing new changed the key", test.name)
			}
		}
	}
}

// A new user ID stands before the subkeys, with its signatures.
func TestJoinPutsNamesBeforeSubkeys(t *testing.T) {
	t.Parallel()
	key := keysIn(t, "made/subkey-expired.gpg")[0]
	named, err := ParseKeyring(append(slices.Clone(key.Data), packet(tagUserID, []byte("new name"))...))
	if err != nil {
		t.Fatal(err)
	}
	sections, err := splitKey(joined(t, key, named[0]).Data)
	if err != nil {
		t.Fatal(err)
	}
	var tags []int
	for _, section := range sections {
		tags = append(tags, section.tag)
	}
	if !slices.Equal(tags, []int{tagPublicKey, tagUserID, tagUserID, tagPublicSubkey}) || string(sections[2].body) != "new name" {
		t.Errorf("packets %v", tags)
	}
}

func TestJoinRefuses(t *testing.T) {
	t.Parallel()
	key, other := keysIn(t, "de.asc")[0], keysIn(t, "big8.asc")[0]
	copyWith := func(more []byte) Key {
		keys, err := ParseKeyring(append(slices.Clone(key.Data), more...))
		if err != nil {
			t.Fatal(err)
		}
		return keys[0]
	}
	var names []byte
	for i := range MaxKeyBytes / 2000 {
		names = append(names, packet(tagUserID, bytes.Repeat([]byte{byte('a' + i%26), byte('0' + i/26%10)}, 1000))...)
	}
	for want, copied := range map[string]Key{
		"another key": other,
		"damaged":     copyWith(packet(tagSignature, []byte{4, 0x20})),
		"larger than": copyWith(names),
	} {
		if _, err := key.Join(copied); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v; want %q", err, want)
		}
	}
}
