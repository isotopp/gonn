package pgpcontrol

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// today is the time of the checks in these tests, unless they say another.
var today = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

const (
	deKey   = "5BB05288BF55194F667DC2AE16262825"
	big8Key = "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7"
)

// keysIn reads the keys of a file in testdata.
func keysIn(t testing.TB, names ...string) (keys []Key) {
	t.Helper()
	for _, name := range names {
		data := testdata(t, name)
		if filepath.Ext(name) == ".asc" {
			key, err := ParseKeyFile(data)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			keys = append(keys, key)
			continue
		}
		ring, err := ParseKeyring(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		keys = append(keys, ring...)
	}
	return keys
}

func TestRealMessages(t *testing.T) {
	keys := keysIn(t, "de.asc", "big8.asc", "us.asc")
	for _, test := range []struct {
		name, old, new string
		want           Outcome
		key            string
		signedAt       int64
	}{
		{"big8-newgroup", "", "", Good, big8Key, 1696968002},
		{"big8-newgroup-old-key", "", "", UnknownKey, "", 0},
		{"de-newgroup", "", "", Good, deKey, 1781760789},
		{"de-rmgroup", "", "", Good, deKey, 1782544708},
		{"de-checkgroups", "", "", Good, deKey, 1796414032},
		// With DSA and SHA-1.
		{"us-checkgroups", "", "", Good, "BB96EB2CCFD075C8E9DEC2C21DA29D87B73CAF1B", 1601592712},
		{"us-checkgroups", "us.arts\t", "us.arms\t", Bad, "", 0},
		// Not signed, so of no weight.
		{"de-newgroup", "Lines: 40", "Lines: 41", Good, deKey, 1781760789},
		{"de-newgroup", "Control: newgroup de.comp", "Control: newgroup de.camp", Bad, "", 0},
		{"de-newgroup", "Date: Thu, 18 Jun", "Date: Fri, 19 Jun", Bad, "", 0},
		{"big8-newgroup", "Message-ID: <cmsg", "Message-ID: <dmsg", Bad, "", 0},
		{"de-checkgroups", "de.comp.lang.c\t", "de.comp.lang.d\t", Bad, "", 0},
		{"de-newgroup", "n6Gfi", "n6Gfj", Bad, "", 0},
		{"de-newgroup", "=fmBC", "=fmBD", Bad, "", 0},
	} {
		raw := article(t, test.name)
		if !bytes.Contains(raw, []byte(test.old)) {
			t.Fatalf("%q is not in %s", test.old, test.name)
		}
		got := Check(keys, bytes.Replace(raw, []byte(test.old), []byte(test.new), 1), today)
		if got.Outcome != test.want || got.Fingerprint != test.key || test.want == Good && got.SignedAt.Unix() != test.signedAt || (got.Reason == "") != (test.want == Good) {
			t.Errorf("%s with %q: %+v, want %s", test.name, test.new, got, test.want)
		}
	}
	if got := Check(nil, article(t, "de-newgroup"), today); got.Outcome != UnknownKey {
		t.Errorf("without keys: %+v", got)
	}
	// A key that is not the right one but says that it has the ID.
	other := keysIn(t, "big8.asc")[0]
	other.parts[0].keyID = keys[0].ID
	if got := Check([]Key{other}, article(t, "de-newgroup"), today); got.Outcome != Bad {
		t.Errorf("another key with the same ID: %+v", got)
	}
	if got := Check([]Key{other, keys[0]}, article(t, "de-newgroup"), today); got.Outcome != Good || got.Fingerprint != deKey {
		t.Errorf("two keys with the same ID: %+v", got)
	}
}

// maker makes keys and signatures.
type maker struct {
	t      testing.TB
	secret *rsa.PrivateKey
	part   signer
	id     []byte
}

const madeAt = 1_600_000_000

func newMaker(t testing.TB) maker {
	t.Helper()
	secret, err := rsa.GenerateKey(rand.Reader, minRSABits)
	if err != nil {
		t.Fatal(err)
	}
	body := binary.BigEndian.AppendUint32([]byte{4}, madeAt)
	body = append(body, algorithmRSA)
	body = append(append(body, number(secret.N)...), number(big.NewInt(int64(secret.E)))...)
	key, err := parsePublicKey(body)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 8)
	if _, ok := new(big.Int).SetString(key.ID, 16); !ok {
		t.Fatal(key.ID)
	}
	n, _ := new(big.Int).SetString(key.ID, 16)
	n.FillBytes(id)
	return maker{t: t, secret: secret, part: key.parts[0], id: id}
}

func number(n *big.Int) []byte {
	return append([]byte{byte(n.BitLen() >> 8), byte(n.BitLen())}, n.Bytes()...)
}

// part returns a subpacket.
func part(kind byte, data ...byte) []byte { return append([]byte{byte(len(data) + 1), kind}, data...) }

func seconds(kind byte, n uint32) []byte { return part(kind, binary.BigEndian.AppendUint32(nil, n)...) }

// sign returns the contents of a signature of version 4, made a day after the
// key unless signed says another time.
func (m maker) sign(class, hash byte, signed, unsigned []byte, content ...[]byte) []byte {
	m.t.Helper()
	if !bytes.HasPrefix(signed, []byte{5, partCreated}) {
		signed = append(seconds(partCreated, madeAt+86400), signed...)
	}
	hashed := append([]byte{4, class, algorithmRSA, hash, byte(len(signed) >> 8), byte(len(signed))}, signed...)
	trailer := binary.BigEndian.AppendUint32(append(bytes.Clone(hashed), 4, 0xff), uint32(len(hashed)))
	unsigned = append(part(partIssuer, m.id...), unsigned...)
	body := append(append(hashed, byte(len(unsigned)>>8), byte(len(unsigned))), unsigned...)
	return m.finish(body, hash, append(slices.Concat(content...), trailer...))
}

// sign3 is sign for version 3.
func (m maker) sign3(class, hash byte, content ...[]byte) []byte {
	body := append(binary.BigEndian.AppendUint32([]byte{3, 5, class}, madeAt+86400), m.id...)
	return m.finish(append(body, algorithmRSA, hash), hash, append(slices.Concat(content...), body[2:7]...))
}

func (m maker) finish(body []byte, hash byte, content []byte) []byte {
	kind, known := goodHashes[hash]
	if !known {
		kind = crypto.SHA1
	}
	sum := kind.New()
	sum.Write(content)
	digest := sum.Sum(nil)
	made, err := rsa.SignPKCS1v15(nil, m.secret, kind, digest)
	if err != nil {
		m.t.Fatal(err)
	}
	return append(append(body, digest[:2]...), number(new(big.Int).SetBytes(made))...)
}

// message returns the article small with a signature by m.
func (m maker) message(make func(text []byte) []byte) []byte {
	m.t.Helper()
	_, text, err := signedMessage([]byte(small))
	if err != nil {
		m.t.Fatal(err)
	}
	return signedWith(packed(2, make(text)...))
}

func (m maker) signedNow() []byte {
	return m.message(func(text []byte) []byte { return m.sign(classBinary, 8, nil, nil, text) })
}

// ring makes a keyring of the key, packets, and a name that the key has signed
// when it was made, and reads it.
func (m maker) ring(packets ...[]byte) []Key {
	m.t.Helper()
	keys, err := ParseKeyring(slices.Concat(append([][]byte{packed(tagPublicKey, m.part.packet...)}, append(packets, m.signedName()...)...)...))
	if err != nil {
		m.t.Fatal(err)
	}
	return keys
}

func (m maker) signedName() [][]byte {
	return [][]byte{packed(tagUserID, 'z'), packed(tagSignature, m.sign(0x13, 8, seconds(partCreated, madeAt), nil, m.part.asSigned(), []byte{0xb4, 0, 0, 0, 1, 'z'})...)}
}

var aName = packed(tagUserID, 'a')

// goodHashes are those of RFC 4880 section 9.4 that gonn takes, by number. They are
// written down here, so that a change of the table in the code is noticed. 3 is
// RIPEMD-160, and 4 to 7 are reserved. 12 and 14 are SHA-3 in RFC 9580 section 9.5.
var goodHashes = map[byte]crypto.Hash{
	1:  crypto.MD5,
	2:  crypto.SHA1,
	8:  crypto.SHA256,
	9:  crypto.SHA384,
	10: crypto.SHA512,
	11: crypto.SHA224,
}

func TestHashesAndVersions(t *testing.T) {
	t.Parallel()
	m := newMaker(t)
	keys := m.ring(aName)
	for hash := range byte(16) {
		want := Unchecked
		if _, good := goodHashes[hash]; good {
			want = Good
		}
		if hash == 1 { // The key has version 4, and MD5 is for older ones.
			want = Unchecked
		}
		for name, raw := range map[string][]byte{
			"4, binary": m.message(func(text []byte) []byte { return m.sign(classBinary, hash, nil, nil, text) }),
			"4, text":   m.message(func(text []byte) []byte { return m.sign(classText, hash, nil, nil, withCRLF(text)) }),
			"3, binary": m.message(func(text []byte) []byte { return m.sign3(classBinary, hash, text) }),
			"3, text":   m.message(func(text []byte) []byte { return m.sign3(classText, hash, withCRLF(text)) }),
		} {
			if got := Check(keys, raw, today); got.Outcome != want || want == Good && got.SignedAt.Unix() != madeAt+86400 {
				t.Errorf("hash %d, version %s: %+v, want %s", hash, name, got, want)
			}
			altered := bytes.Replace(raw, []byte("newgroup a.b\r\nMessage"), []byte("newgroup a.c\r\nMessage"), 1)
			if got := Check(keys, altered, today); want == Good && got.Outcome != Bad || got.Outcome == Good {
				t.Errorf("hash %d, version %s, altered: %+v", hash, name, got)
			}
		}
	}
	// A key that is withdrawn is told as that, whatever the hash.
	revoked := m.ring(packed(tagSignature, m.sign(classRevocation, 8, nil, nil, m.part.asSigned())...))
	if got := Check(revoked, m.message(func(text []byte) []byte { return m.sign(classBinary, 1, nil, nil, text) }), today); got.Outcome != Bad || got.Reason != "the key is revoked" {
		t.Errorf("MD5 by a revoked key: %+v", got)
	}
	// The two classes are not the same.
	if got := Check(keys, m.message(func(text []byte) []byte { return m.sign(classText, 8, nil, nil, text) }), today); got.Outcome != Bad {
		t.Errorf("class 01 over a text with LF: %+v", got)
	}
}

func TestConditionsOfASignature(t *testing.T) {
	t.Parallel()
	m := newMaker(t)
	keys := m.ring(aName)
	day := 86400
	at := func(offset int) []byte { return seconds(partCreated, uint32(madeAt+offset)) }
	for _, test := range []struct {
		name   string
		signed []byte
		now    time.Time
		want   Outcome
		reason string
	}{
		{"not yet past its date", append(at(day), seconds(partLasts, 100)...), time.Unix(madeAt+int64(day)+99, 0), Good, ""},
		{"past its date", append(at(day), seconds(partLasts, 100)...), time.Unix(madeAt+int64(day)+100, 0), Bad, "past its date"},
		{"older than its key", at(-1), today, Unchecked, "older than its key"},
		{"as old as its key", at(0), today, Good, ""},
		{"without a time", seconds(partCreated, 0), today, Unchecked, "when it was made"},
		{"unknown condition", append(at(day), part(0x80|100, 1)...), today, Bad, "condition of type 100"},
		{"unknown note", append(at(day), part(100, 1)...), today, Good, ""},
		{"critical notation", append(at(day), part(0x80|20, 1)...), today, Bad, "condition of type 20"},
		{"critical time", append([]byte{5, 0x80 | partCreated}, at(day)[2:]...), today, Good, ""},
		{"key from the future", at(day), time.Unix(madeAt-1, 0), Unchecked, "from the future"},
	} {
		raw := m.message(func(text []byte) []byte { return m.signExactly(test.signed, text) })
		if got := Check(keys, raw, test.now); got.Outcome != test.want || !strings.Contains(got.Reason, test.reason) {
			t.Errorf("%s: %+v, want %s with %q", test.name, got, test.want, test.reason)
		}
	}
	// Only the signed part counts.
	raw := m.message(func(text []byte) []byte {
		return m.signExactly(part(100, 1), text)
	})
	if got := Check(keys, raw, today); got.Outcome != Unchecked {
		t.Errorf("no time in the signed part: %+v", got)
	}
}

// signExactly signs text with exactly these signed subpackets.
func (m maker) signExactly(signed, text []byte) []byte {
	hashed := append([]byte{4, classBinary, algorithmRSA, 8, 0, byte(len(signed))}, signed...)
	trailer := binary.BigEndian.AppendUint32(append(bytes.Clone(hashed), 4, 0xff), uint32(len(hashed)))
	unsigned := slices.Concat(part(partIssuer, m.id...), seconds(partCreated, madeAt+5))
	return m.finish(append(append(hashed, 0, byte(len(unsigned))), unsigned...), 8, slices.Concat(text, trailer))
}

// A key that is past its date is good, unless it is revoked. Only a revocation
// by the key counts.
func TestRevokedAndExpiredKeys(t *testing.T) {
	t.Parallel()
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
		keys, err := ParseKeyring(test.keyring)
		if err != nil || len(keys) != 1 || !bytes.Equal(keys[0].Data, test.keyring) {
			t.Fatalf("%s: %+v, %v", test.name, keys, err)
		}
		raw := article(t, "made/"+test.article)
		got := Check(keys, raw, today)
		if got.Outcome != test.want || got.KeyExpired != (test.want == Good) || test.want == Bad && got.Reason != "the key is revoked" {
			t.Errorf("%s: %+v, want %s", test.name, got, test.want)
		}
		if test.article != "subkey" && (keys[0].Revoked != (test.want == Bad) || keys[0].Expires.IsZero() != (test.article == "lasting")) {
			t.Errorf("%s: revoked %v, ends %s", test.name, keys[0].Revoked, keys[0].Expires)
		}
	}
}

func TestWhatAKeySaysOfItself(t *testing.T) {
	t.Parallel()
	m, other := newMaker(t), newMaker(t)
	raw := m.signedNow()
	key := m.part.asSigned()
	named := func(name string) []byte {
		return append([]byte{0xb4, 0, 0, 0, byte(len(name))}, name...)
	}
	const year = 365 * 86400
	at := func(offset uint32) []byte { return seconds(partCreated, madeAt+offset) }
	cert := func(by maker, name string, signed ...[]byte) []byte {
		return packed(tagSignature, by.sign(0x13, 8, slices.Concat(signed...), nil, key, named(name))...)
	}
	direct := func(signed ...[]byte) []byte {
		return packed(tagSignature, m.sign(classDirect, 8, slices.Concat(signed...), nil, key)...)
	}
	bName := packed(tagUserID, 'b')
	for _, test := range []struct {
		name    string
		packets [][]byte
		revoked bool
		ends    int64 // Seconds after the key was made.
	}{
		{"no signature", [][]byte{aName}, false, 0},
		{"without an end", [][]byte{aName, cert(m, "a")}, false, 0},
		{"an end", [][]byte{aName, cert(m, "a", seconds(partKeyLasts, year))}, false, year},
		{"an end by another key", [][]byte{aName, cert(other, "a", seconds(partKeyLasts, year))}, false, 0},
		{"an end on another name", [][]byte{aName, cert(m, "b", seconds(partKeyLasts, year))}, false, 0},
		{"an end that is moved", [][]byte{aName, cert(m, "a", at(9), seconds(partKeyLasts, 2*year)), cert(m, "a", at(5), seconds(partKeyLasts, year))}, false, 2 * year},
		{"an end that is lifted", [][]byte{aName, cert(m, "a", at(5), seconds(partKeyLasts, year)), cert(m, "a", at(9))}, false, 0},
		{"two names", [][]byte{aName, cert(m, "a", at(5), seconds(partKeyLasts, year)), bName, cert(m, "b", at(9), seconds(partKeyLasts, 3*year))}, false, 3 * year},
		{"an end of the key itself", [][]byte{direct(at(5), seconds(partKeyLasts, 4*year)), aName, cert(m, "a", at(9), seconds(partKeyLasts, year))}, false, 4 * year},
		{"revoked", [][]byte{packed(tagSignature, m.sign(classRevocation, 8, nil, nil, key)...), aName}, true, 0},
		{"revoked, version 3", [][]byte{packed(tagSignature, m.sign3(classRevocation, 1, key)...), aName}, true, 0},
		{"revoked, at the end of the key", [][]byte{aName, cert(m, "a"), packed(tagSignature, m.sign(classRevocation, 8, nil, nil, key)...)}, true, 0},
		{"revoked, and a newer signature", [][]byte{packed(tagSignature, m.sign(classRevocation, 8, at(5), nil, key)...), aName, cert(m, "a", at(9))}, true, 0},
		{"revoked by another key", [][]byte{packed(tagSignature, other.sign(classRevocation, 8, nil, nil, key)...), aName}, false, 0},
		{"revocation of another key", [][]byte{packed(tagSignature, m.sign(classRevocation, 8, nil, nil, other.part.asSigned())...), aName}, false, 0},
		{"a name is revoked", [][]byte{aName, packed(tagSignature, m.sign(classNameRevoked, 8, nil, nil, key, named("a"))...)}, false, 0},
	} {
		keys := m.ring(test.packets...)
		var ends time.Time
		if test.ends > 0 {
			ends = time.Unix(madeAt+test.ends, 0)
		}
		if got := keys[0]; got.Revoked != test.revoked || !got.Expires.Equal(ends) {
			t.Errorf("%s: revoked %v, ends %s; want %v, %s", test.name, got.Revoked, got.Expires, test.revoked, ends)
		}
		want := Good
		if test.revoked {
			want = Bad
		}
		if got := Check(keys, raw, today); got.Outcome != want || got.KeyExpired != (want == Good && !ends.IsZero() && ends.Before(today)) {
			t.Errorf("%s: %+v, want %s", test.name, got, want)
		}
	}
}

func TestSubkeys(t *testing.T) {
	t.Parallel()
	m, sub, other := newMaker(t), newMaker(t), newMaker(t)
	raw := sub.signedNow()
	pair := [][]byte{m.part.asSigned(), sub.part.asSigned()}
	subkey := packed(tagPublicSubkey, sub.part.packet...)
	backBy := func(by maker, class byte, of ...[]byte) []byte {
		body := by.sign(class, 8, nil, nil, of...)
		return slices.Concat([]byte{255, 0, 0, byte((len(body) + 1) >> 8), byte(len(body) + 1), partSignature}, body)
	}
	back := backBy(sub, classBack, pair...)
	forSigning := part(partKeyFlags, 2)
	bind := func(by maker, signed, unsigned []byte) []byte {
		return packed(tagSignature, by.sign(classBinding, 8, signed, unsigned, pair...)...)
	}
	later := seconds(partCreated, madeAt+2*86400)
	for _, test := range []struct {
		name    string
		packets [][]byte
		want    Outcome
		reason  string
		expired bool
	}{
		{"bound", [][]byte{subkey, bind(m, forSigning, back)}, Good, "", false},
		{"bound, back signature in the signed part", [][]byte{subkey, bind(m, slices.Concat(forSigning, back), nil)}, Good, "", false},
		{"bound, without flags", [][]byte{subkey, bind(m, nil, back)}, Good, "", false},
		{"not bound", [][]byte{subkey}, Unchecked, "has not signed the subkey", false},
		{"bound by another key", [][]byte{subkey, bind(other, forSigning, back)}, Unchecked, "has not signed the subkey", false},
		{"bound by itself", [][]byte{subkey, bind(sub, forSigning, back)}, Unchecked, "has not signed the subkey", false},
		{"not for signing", [][]byte{subkey, bind(m, part(partKeyFlags, 12), back)}, Unchecked, "not for signing", false},
		{"no longer for signing", [][]byte{subkey, bind(m, forSigning, back), bind(m, slices.Concat(later, part(partKeyFlags, 12)), back)}, Unchecked, "not for signing", false},
		{"no back signature", [][]byte{subkey, bind(m, forSigning, nil)}, Unchecked, "has not signed the key", false},
		{"back signature by the key", [][]byte{subkey, bind(m, forSigning, backBy(m, classBack, pair...))}, Unchecked, "has not signed the key", false},
		{"back signature for another key", [][]byte{subkey, bind(m, forSigning, backBy(sub, classBack, other.part.asSigned(), pair[1]))}, Unchecked, "has not signed the key", false},
		{"back signature of a wrong class", [][]byte{subkey, bind(m, forSigning, backBy(sub, classBinding, pair...))}, Unchecked, "has not signed the key", false},
		{"unknown condition", [][]byte{subkey, bind(m, slices.Concat(forSigning, part(0x80|100, 1)), back)}, Unchecked, "has not signed the subkey", false},
		{"revoked", [][]byte{subkey, bind(m, forSigning, back), packed(tagSignature, m.sign(classSubkeyRevoked, 8, nil, nil, pair...)...)}, Bad, "revoked", false},
		{"revoked, bound again", [][]byte{subkey, packed(tagSignature, m.sign(classSubkeyRevoked, 8, nil, nil, pair...)...), bind(m, slices.Concat(later, forSigning), back)}, Bad, "revoked", false},
		{"there twice, once revoked", [][]byte{subkey, packed(tagSignature, m.sign(classSubkeyRevoked, 8, nil, nil, pair...)...), subkey, bind(m, forSigning, back)}, Bad, "revoked", false},
		{"revoked by another key", [][]byte{subkey, bind(m, forSigning, back), packed(tagSignature, other.sign(classSubkeyRevoked, 8, nil, nil, pair...)...)}, Good, "", false},
		{"expired", [][]byte{subkey, bind(m, slices.Concat(forSigning, seconds(partKeyLasts, 100)), back)}, Good, "", true},
		{"bound for a time", [][]byte{subkey, bind(m, slices.Concat(forSigning, seconds(partLasts, 100)), back)}, Unchecked, "no longer belongs", false},
		{"the key is revoked", [][]byte{packed(tagSignature, m.sign(classRevocation, 8, nil, nil, pair[0])...), subkey, bind(m, forSigning, back)}, Bad, "revoked", false},
	} {
		keys := m.ring(append(m.signedName(), test.packets...)...)
		got := Check(keys, raw, today)
		if got.Outcome != test.want || !strings.Contains(got.Reason, test.reason) || got.KeyExpired != test.expired ||
			test.want == Good && got.Fingerprint != keys[0].Fingerprint {
			t.Errorf("%s: %+v, want %s with %q", test.name, got, test.want, test.reason)
		}
	}
}

func TestKeysThatAreNoUse(t *testing.T) {
	t.Parallel()
	rsaKey := func(bits int, e int64, odd bool) []byte {
		n := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
		if odd {
			n.SetBit(n, 0, 1)
		}
		return append(append([]byte{4, 0, 0, 0, 1, algorithmRSA}, number(n)...), number(big.NewInt(e))...)
	}
	dsaKey := func(bits uint) []byte {
		body := []byte{4, 0, 0, 0, 1, algorithmDSA}
		for _, size := range []uint{bits, 160, 160, 160} {
			body = append(body, number(new(big.Int).Lsh(big.NewInt(1), size-1))...)
		}
		return body
	}
	for _, test := range []struct {
		name, want string
		body       []byte
	}{
		{"1023 bits", "only 1023 bits", rsaKey(1023, 65537, true)},
		// Only the signature of its own is missing.
		{"1024 bits", "neither itself nor a name", rsaKey(1024, 65537, true)},
		{"16384 bits", "neither itself nor a name", rsaKey(16384, 65537, true)},
		{"16385 bits", "has 16385 bits", rsaKey(16385, 65537, true)},
		{"DSA of 1023 bits", "DSA keys from 1024 to 3072", dsaKey(1023)},
		{"DSA of 1024 bits", "neither itself nor a name", dsaKey(1024)},
		{"DSA of 3072 bits", "neither itself nor a name", dsaKey(3072)},
		{"exponent 1", "not for RSA", rsaKey(2048, 1, true)},
		{"even exponent", "not for RSA", rsaKey(2048, 4, true)},
		{"huge exponent", "not for RSA", rsaKey(2048, 1<<32+1, true)},
		{"even modulus", "not for RSA", rsaKey(2048, 3, false)},
	} {
		data := append(packed(tagPublicKey, test.body...), aName...)
		keys, err := ParseKeyring(data)
		if err != nil {
			t.Errorf("%s: a keyring with it cannot be read: %v", test.name, err)
			continue
		}
		_, err = ParseKeyFile(data)
		if unusable := keys[0].Unusable(); err == nil || unusable == nil || !strings.Contains(err.Error(), test.want) || err.Error() != unusable.Error() {
			t.Errorf("%s: %v, %v; want %q", test.name, err, unusable, test.want)
		}
	}
	m, other := newMaker(t), newMaker(t)
	bare := packed(tagPublicKey, m.part.packet...)
	name := []byte{0xb4, 0, 0, 0, 1, 'a'}
	for _, test := range []struct {
		name string
		by   []byte
		want bool
	}{
		{"by the key, on its name", m.sign(0x10, 8, nil, nil, m.part.asSigned(), name), true},
		{"by the key, on itself", m.sign(classDirect, 8, nil, nil, m.part.asSigned()), true},
		{"by another key", other.sign(0x10, 8, nil, nil, m.part.asSigned(), name), false},
		{"on another name", m.sign(0x10, 8, nil, nil, m.part.asSigned(), []byte{0xb4, 0, 0, 0, 1, 'b'}), false},
		{"for a time", m.sign(0x10, 8, seconds(partLasts, 9), nil, m.part.asSigned(), name), false},
	} {
		keys, err := ParseKeyring(slices.Concat(bare, aName, packed(tagSignature, test.by...)))
		if err != nil || (keys[0].Unusable() == nil) != test.want {
			t.Errorf("signature %s: %v, %v", test.name, err, keys[0].Unusable())
		}
	}
	// Who damages a revocation must not bring the key back.
	for name, damaged := range map[string][]byte{"cut short": m.sign(classRevocation, 8, nil, nil, m.part.asSigned())[:40], "of version 6": {6, classRevocation, 1, 8}} {
		if got := Check(m.ring(packed(tagSignature, damaged...)), m.signedNow(), today); got.Outcome != Unchecked || !strings.Contains(got.Reason, "the key is damaged") {
			t.Errorf("a revocation %s: %+v", name, got)
		}
	}
	own := packed(tagSignature, m.sign(0x13, 8, nil, nil, []byte("nothing"))...)
	if keys := m.ring(aName, bytes.Repeat(own, maxOwnSignatures-1)); keys[0].Unusable() != nil {
		t.Error(keys[0].Unusable())
	}
	keys := m.ring(aName, bytes.Repeat(own, maxOwnSignatures))
	if got := Check(keys, m.signedNow(), today); got.Outcome != Unchecked || !strings.Contains(got.Reason, "more than 500 signatures") {
		t.Errorf("a key with too many signatures: %+v", got)
	}
}

// A revocation that gonn cannot check, or that is not where it belongs, must not
// be passed over.
func TestRevocationsThatAreEasyToMiss(t *testing.T) {
	t.Parallel()
	m, sub, other := newMaker(t), newMaker(t), newMaker(t)
	key := m.part.asSigned()
	pair := [][]byte{key, sub.part.asSigned()}
	photo := []byte{0xc0 | tagAttribute, 1, 1}
	revocation := m.sign(classRevocation, 8, nil, nil, key)
	// The part that names the key is in the unsigned area, alone.
	withoutID := func(m maker, signature []byte) []byte {
		id := append([]byte{0, 10}, part(partIssuer, m.id...)...)
		if !bytes.Contains(signature, id) {
			t.Fatal("no key ID")
		}
		return packed(tagSignature, bytes.Replace(signature, id, []byte{0, 0}, 1)...)
	}
	fingerprint := make([]byte, 20)
	n, _ := new(big.Int).SetString(fingerprint4(other.part.packet), 16)
	n.FillBytes(fingerprint)
	names := packed(tagSignature, m.sign(classDirect, 8, part(partRevoker, append([]byte{0x80, algorithmRSA}, fingerprint...)...), nil, key)...)
	byOther := packed(tagSignature, other.sign(classRevocation, 8, nil, nil, key)...)
	byOtherAlgorithm := bytes.Replace(byOther, []byte{4, classRevocation, algorithmRSA}, []byte{4, classRevocation, 19}, 1)
	onlyFingerprint := withoutID(other, other.sign(classRevocation, 8, part(33, append([]byte{4}, fingerprint...)...), nil, key))
	subkey := slices.Concat(packed(tagPublicSubkey, sub.part.packet...))
	back := sub.sign(classBack, 8, nil, nil, pair...)
	bound := packed(tagSignature, m.sign(classBinding, 8, part(partKeyFlags, 2),
		slices.Concat([]byte{255, 0, 0, byte((len(back) + 1) >> 8), byte(len(back) + 1), partSignature}, back), pair...)...)
	for _, test := range []struct {
		name    string
		by      maker
		packets [][]byte
		want    Outcome
		reason  string
	}{
		{"behind a photo", m, [][]byte{aName, photo, packed(tagSignature, revocation...)}, Bad, "revoked"},
		{"with RIPEMD-160", m, [][]byte{packed(tagSignature, m.sign(classRevocation, 3, nil, nil, key)...)}, Unchecked, "may be revoked: gonn does not know the hash 3"},
		{"with MD5", m, [][]byte{packed(tagSignature, m.sign(classRevocation, 1, nil, nil, key)...)}, Bad, "revoked"},
		{"with RIPEMD-160 and with another hash", m, [][]byte{packed(tagSignature, m.sign(classRevocation, 3, nil, nil, key)...), packed(tagSignature, revocation...)}, Bad, "revoked"},
		{"without a key ID", m, [][]byte{withoutID(m, revocation)}, Bad, "revoked"},
		{"without a key ID, by another key", m, [][]byte{withoutID(other, other.sign(classRevocation, 8, nil, nil, key))}, Good, ""},
		{"by a key that may revoke it", m, [][]byte{byOther, names}, Unchecked, "may be revoked by the key " + other.part.keyID},
		{"by such a key that is named by its fingerprint alone", m, [][]byte{names, onlyFingerprint}, Unchecked, "may be revoked by the key " + other.part.keyID},
		{"by such a key with another algorithm", m, [][]byte{names, byOtherAlgorithm}, Unchecked, "may be revoked by the key " + other.part.keyID},
		{"another key may revoke it and has not", m, [][]byte{names}, Good, ""},
		{"by a key that may not", m, [][]byte{byOther}, Good, ""},
		{"subkey, with RIPEMD-160", sub, [][]byte{subkey, bound, packed(tagSignature, m.sign(classSubkeyRevoked, 3, nil, nil, pair...)...)}, Unchecked, "may be revoked"},
		{"subkey, without a key ID", sub, [][]byte{subkey, bound, withoutID(m, m.sign(classSubkeyRevoked, 8, nil, nil, pair...))}, Bad, "revoked"},
		{"subkey, by a key that may revoke", sub, [][]byte{names, byOther, subkey, bound}, Unchecked, "may be revoked by"},
	} {
		keys := m.ring(append(m.signedName(), test.packets...)...)
		// It must still be there when the keyring is read again.
		again, err := ParseKeyring(keys[0].Data)
		if err != nil {
			t.Fatal(err)
		}
		for _, keys := range [][]Key{keys, again} {
			if got := Check(keys, test.by.signedNow(), today); got.Outcome != test.want || !strings.Contains(got.Reason, test.reason) {
				t.Errorf("%s: %+v, want %s with %q", test.name, got, test.want, test.reason)
			}
		}
	}
}

// The size of a file must bound the time to read the keys in it, whoever made it.
func TestReadingAKeyFileIsQuick(t *testing.T) {
	t.Parallel()
	odd := func(bits uint) *big.Int { return new(big.Int).SetBit(new(big.Int).Lsh(big.NewInt(1), bits-1), 0, 1) }
	prime := func(bits uint, less int64) *big.Int {
		return new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), bits), big.NewInt(less))
	}
	q := prime(256, 189)
	key := func(algorithm byte, numbers ...*big.Int) []byte {
		body := append(binary.BigEndian.AppendUint32([]byte{4}, madeAt), algorithm)
		for _, n := range numbers {
			body = append(body, number(n)...)
		}
		return body
	}
	for _, test := range []struct {
		name, want string
		body       []byte
	}{
		{"RSA", "neither itself nor a name", key(algorithmRSA, odd(16384), big.NewInt(1<<31-1))},
		{"DSA of 3073 bits", "DSA keys from 1024 to 3072", key(algorithmDSA, odd(3073), q, odd(3000), odd(3000))},
	} {
		parsed, err := parsePublicKey(test.body)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := new(big.Int).SetString(parsed.ID, 16)
		id := n.FillBytes(make([]byte, 8))
		for name, numbers := range map[string][]byte{"short": {0, 1, 1, 0, 1, 1}, "long": append(number(prime(159, 1)), number(prime(158, 1))...)} {
			if test.name == "RSA" {
				if numbers = numbers[:3]; name == "long" {
					numbers = number(odd(16383))
				}
			}
			own := slices.Concat([]byte{4, classDirect, test.body[5], 8, 0, 6}, seconds(partCreated, madeAt), []byte{0, 10}, part(partIssuer, id...), []byte{0, 0}, numbers)
			// As many keys as the file has room for, each with as many signatures as count.
			one, sig := append(packed(tagPublicKey, test.body...), aName...), packed(tagSignature, own...)
			one = append(one, bytes.Repeat(sig, min(maxOwnSignatures, (MaxKeyBytes-len(one))/len(sig)))...)
			file := bytes.Repeat(one, MaxKeyBytes/len(one))
			began := time.Now()
			keys, err := ParseKeyring(file)
			took := time.Since(began)
			t.Logf("%s, %s numbers, %d keys: %s", test.name, name, len(keys), took)
			// Ten times what it takes on a laptop, for a slow machine that is busy.
			if err != nil || keys[0].Unusable() == nil || !strings.Contains(keys[0].Unusable().Error(), test.want) || took > 10*time.Second {
				t.Errorf("%s, %s numbers: %v, %v, in %s", test.name, name, err, keys[0].Unusable(), took)
			}
		}
	}
}

// A signature that the key has made of something else, or in another form, must
// not become one of the article.
func TestASignatureFitsOnlyAsItWasMade(t *testing.T) {
	t.Parallel()
	m := newMaker(t)
	keys := m.ring(aName)
	_, text, err := signedMessage([]byte(small))
	if err != nil {
		t.Fatal(err)
	}
	four, three := m.sign(classBinary, 8, nil, nil, text), m.sign3(classBinary, 8, text)
	change := func(body []byte, at int, to byte) []byte {
		body = bytes.Clone(body)
		body[at] = to
		return body
	}
	_, rest, err := parseVersion4(four)
	if err != nil {
		t.Fatal(err)
	}
	// What version 4 hashes at the end, read as the class and time of version 3.
	ending := append(append([]byte{3, 5, 0xff, 0, 0, 0, 12}, m.id...), algorithmRSA, 8, 0, 0)
	for name, body := range map[string][]byte{
		"version 4, another class":            change(four, 1, classText),
		"version 4, another hash":             change(four, 3, 10),
		"version 4, another time":             change(four, 9, four[9]^1),
		"version 4, a signed part cut off":    slices.Concat([]byte{4, 0, algorithmRSA, 8, 0, 0}, four[12:]),
		"version 3, another class":            change(three, 2, classText),
		"version 3, another time":             change(three, 6, three[6]^1),
		"version 3, another hash":             change(three, 16, 2),
		"version 4 as version 3":              slices.Concat(three[:19], rest),
		"version 4 as version 3, by its end":  slices.Concat(ending, rest),
		"version 3 as version 4":              slices.Concat(four[:len(four)-len(rest)], three[19:]),
		"of the key and its name":             m.sign(classCertification, 8, nil, nil, m.part.asSigned(), text),
		"of the key, said to be of a text":    change(m.sign(classDirect, 8, nil, nil, m.part.asSigned()), 1, classBinary),
		"of the text, said to be of a key":    m.sign(classDirect, 8, nil, nil, text),
		"of the text without its first line":  m.sign(classBinary, 8, nil, nil, text[bytes.IndexByte(text, '\n')+1:]),
		"of the text and one more empty line": m.sign(classBinary, 8, nil, nil, text, []byte("\n")),
	} {
		if got := Check(keys, signedWith(packed(tagSignature, body...)), today); got.Outcome != Bad {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for name, body := range map[string][]byte{"version 4": four, "version 3": three} {
		if got := Check(keys, signedWith(packed(tagSignature, body...)), today); got.Outcome != Good {
			t.Errorf("%s, as it was made: %+v", name, got)
		}
	}
}

// Two names signed in the same second must not give one end today and the other
// tomorrow. GnuPG takes the earlier.
func TestTheEarlierEndCounts(t *testing.T) {
	t.Parallel()
	m := newMaker(t)
	cert := func(name byte, lasts uint32) []byte {
		return slices.Concat(packed(tagUserID, name), packed(tagSignature, m.sign(0x13, 8, seconds(partKeyLasts, lasts), nil, m.part.asSigned(), []byte{0xb4, 0, 0, 0, 1, name})...))
	}
	for range 10 {
		for _, packets := range [][][]byte{{cert('a', 5), cert('b', 7)}, {cert('a', 7), cert('b', 5)}, {cert('a', 5), cert('b', 0)}} {
			if key := m.ring(packets...)[0]; key.Expires.Unix() != madeAt+5 {
				t.Fatalf("ends %s", key.Expires)
			}
		}
	}
}

// FuzzCheck checks that no change to a signature packet makes a good signature
// for another text, and that none crashes the check.
func FuzzCheck(f *testing.F) {
	m := newMaker(f)
	keys := append(m.ring(aName), keysIn(f, "de.asc", "big8.asc", "made/subkey-expired.gpg")...)
	f.Add(packed(2, signed3(1, algorithmRSA, 0, 9, 1, 0xff)...))
	f.Add(packed(2, m.sign(classBinary, 8, forFuzz, nil, []byte("x"))...))
	f.Fuzz(func(t *testing.T, data []byte) {
		if got := Check(keys, signedWith(data), today); got.Outcome == Good {
			t.Errorf("a good signature from nothing: %+v", got)
		}
	})
}

var forFuzz = slices.Concat(seconds(partLasts, 5), part(partKeyFlags, 2), part(0x80|100, 1))

// FuzzKeyring checks that no keyring crashes the reading of it or a check with it.
func FuzzKeyring(f *testing.F) {
	for _, name := range []string{"expired.gpg", "expired-revoked.gpg", "revoked.gpg", "subkey-expired.gpg", "subkey-expired-revoked.gpg"} {
		f.Add(testdata(f, "made/"+name))
	}
	for _, key := range keysIn(f, "de.asc", "big8.asc") {
		f.Add(key.Data)
	}
	raw := [][]byte{article(f, "made/primary"), article(f, "made/subkey"), article(f, "de-newgroup")}
	f.Fuzz(func(t *testing.T, data []byte) {
		keys, err := ParseKeyring(data)
		if err != nil {
			return
		}
		for _, raw := range raw {
			Check(keys, raw, today)
		}
	})
}

// A check runs in the session of the peer, so its longest time matters. A
// signature that does not fit takes as long as one that does.
func BenchmarkVerify(b *testing.B) {
	for _, test := range []struct{ bits, exponent int }{{1024, 65537}, {4096, 65537}, {16384, 65537}, {16384, 1<<31 - 1}} {
		b.Run(fmt.Sprintf("%d bits, exponent %d", test.bits, test.exponent), func(b *testing.B) {
			modulus := new(big.Int).Lsh(big.NewInt(1), uint(test.bits))
			modulus.Sub(modulus, big.NewInt(1))
			signature := new(big.Int).Rsh(modulus, 1)
			key := verifier{algorithm: algorithmRSA, numbers: [][]byte{modulus.Bytes(), big.NewInt(int64(test.exponent)).Bytes()}}
			sig := signaturePacket{hash: 8, algorithm: algorithmRSA, numbers: [][]byte{signature.Bytes()}}
			for b.Loop() {
				if !errors.Is(key.verify(sig, []byte("text")), errDoesNotFit) {
					b.Fatal("it fits")
				}
			}
		})
	}
}
