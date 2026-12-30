package pgpcontrol

import (
	"bytes"
	"encoding/binary"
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
		}, func(whole, part Key) bool { return len(whole.parts) == 2 && len(part.parts) == 1 }},
	} {
		whole := keysIn(t, test.file)[0]
		part := without(t, whole, test.drop)
		if !test.lost(whole, part) {
			t.Fatalf("%s: the part is no test", test.name)
		}
		if got := joined(t, part, whole); test.lost(whole, got) || got.Revoked != whole.Revoked || len(got.parts) != len(whole.parts) {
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
	unnamed, err := splitKey(key.Data)
	if err != nil {
		t.Fatal(err)
	}
	// Another name in its place, since a key needs one.
	part, err := ParseKeyring(slices.Concat(unnamed[0].packet, packet(tagUserID, []byte("old")), unnamed[2].packet, unnamed[2].signatures[0].packet))
	if err != nil {
		t.Fatal(err)
	}
	sections, err := splitKey(joined(t, part[0], key).Data)
	if err != nil {
		t.Fatal(err)
	}
	var tags []int
	for _, section := range sections {
		tags = append(tags, section.tag)
	}
	if !slices.Equal(tags, []int{tagPublicKey, tagUserID, tagUserID, tagPublicSubkey}) || !bytes.Equal(sections[2].body, unnamed[1].body) {
		t.Errorf("packets %v", tags)
	}
}

// Whoever publishes a copy cannot fill the key up, so that a revocation no longer
// fits.
func TestJoinTakesOnlyWhatTheKeyHasSigned(t *testing.T) {
	t.Parallel()
	key := keysIn(t, "made/subkey-expired.gpg")[0]
	sections, err := splitKey(key.Data)
	if err != nil {
		t.Fatal(err)
	}
	own := sections[1].signatures[0].body
	forged := slices.Clone(own)
	forged[len(forged)-1] ^= 1
	// The issuer is in the part that is not signed. One more part there makes
	// another form of the same signature.
	size := int(binary.BigEndian.Uint16(own[4:]))
	unsigned := 6 + size
	again := slices.Concat(own[:unsigned], binary.BigEndian.AppendUint16(nil, binary.BigEndian.Uint16(own[unsigned:])+3), []byte{2, 100, 7}, own[unsigned+2:])
	if sig, err := parseSignaturePacket(again); err != nil || sig.keyID != key.ID {
		t.Fatalf("the other form: %q, %v", sig.keyID, err)
	}
	foreign := keysIn(t, "de.asc")[0]
	others, err := splitKey(foreign.Data)
	if err != nil {
		t.Fatal(err)
	}
	for name, more := range map[string][]byte{
		"a forged signature":     packet(tagSignature, forged),
		"the same in other form": packet(tagSignature, again),
		"one by another key":     others[1].signatures[0].packet,
		"a name":                 packet(tagUserID, []byte("forged")),
		"a name with another's":  append(packet(tagUserID, []byte("forged")), packet(tagSignature, own)...),
		"a subkey":               packet(tagPublicSubkey, foreign.parts[0].packet),
	} {
		copied, err := ParseKeyring(slices.Concat(sections[0].packet, sections[1].packet, sections[1].signatures[0].packet, more))
		if err != nil {
			t.Fatal(name, err)
		}
		if got := joined(t, key, copied[0]); !bytes.Equal(got.Data, key.Data) {
			t.Errorf("%s was added", name)
		}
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
	sections, err := splitKey(key.Data)
	if err != nil {
		t.Fatal(err)
	}
	signature := sections[len(sections)-1].signatures[0].packet
	for want, copied := range map[string]Key{
		"another key":   other,
		"damaged":       copyWith(packet(tagSignature, []byte{4, 0x20})),
		"more than 500": copyWith(bytes.Repeat(signature, 501)),
	} {
		if _, err := key.Join(copied); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v; want %q", err, want)
		}
	}
}
