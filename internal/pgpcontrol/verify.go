package pgpcontrol

import (
	"bytes"
	"crypto"
	"crypto/dsa" //nolint:staticcheck // Hierarchies such as us.* sign with it.
	_ "crypto/md5"
	"crypto/rsa"
	_ "crypto/sha1"
	_ "crypto/sha256"
	_ "crypto/sha512"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"
)

const (
	// minRSABits is the shortest RSA key that counts. Shorter ones can be broken
	// by anyone, and Go refuses them.
	minRSABits = 1024
	// maxKeyBits is the longest key that counts. A check with one takes some
	// milliseconds.
	maxKeyBits = 16384
	// minDSABits and maxDSABits are the sizes in the standard for DSA (FIPS 186-4
	// §4.2). A check takes longer than with RSA, and shorter keys can be broken.
	minDSABits = 1024
	maxDSABits = 3072
	// maxOwnSignatures bounds the signatures that a key has made on itself.
	// Real keys have some ten. Foreign ones are not checked, and do not count.
	maxOwnSignatures = 500
	// maxBack bounds the signatures by a subkey that are tried. There is one.
	maxBack = 4
)

// hashes are the hashes of signatures (RFC 4880 §9.4). de.* signs with MD5, and
// check takes that for a message only from a key as old.
var hashes = map[byte]crypto.Hash{
	1: crypto.MD5, 2: crypto.SHA1, 8: crypto.SHA256, 9: crypto.SHA384, 10: crypto.SHA512, 11: crypto.SHA224,
}

// ErrMayBeRevoked says that a key has a revocation that gonn cannot check.
var ErrMayBeRevoked = errors.New("the key may be revoked")

var (
	errNoHash     = errors.New("gonn does not know the hash")
	errDoesNotFit = errors.New("the signature does not fit")
)

// verifier is the part of a key or subkey that checks signatures.
type verifier struct {
	keyID     string
	algorithm byte
	created   time.Time
	numbers   [][]byte
	// packet is the contents of the key's packet, which signatures on keys sign.
	packet []byte
}

// unusable returns why no signature can be checked with the key, or nil.
func (v verifier) unusable() error {
	size := bitLength(v.numbers[0])
	switch {
	case v.algorithm == algorithmDSA && (size < minDSABits || size > maxDSABits):
		return fmt.Errorf("the key has %d bits; gonn takes DSA keys from %d to %d", size, minDSABits, maxDSABits)
	case size > maxKeyBits:
		return fmt.Errorf("the key has %d bits, and gonn takes at most %d", size, maxKeyBits)
	case v.algorithm == algorithmDSA:
		if q := bitLength(v.numbers[1]); q != 160 && q != 224 && q != 256 {
			return fmt.Errorf("the key is malformed: q has %d bits", q)
		}
		return nil
	case size < minRSABits:
		return fmt.Errorf("the key has only %d bits, which anyone can break; gonn takes RSA keys from %d", size, minRSABits)
	}
	if e := v.numbers[1]; bitLength(e) > 31 || e[len(e)-1]&1 == 0 || bitLength(e) < 2 || v.numbers[0][len(v.numbers[0])-1]&1 == 0 {
		return errors.New("the key is malformed: such numbers are not for RSA")
	}
	return nil
}

// verify checks that the key has signed content, which are the parts to hash
// before the trailer of the signature. The key must be usable.
func (v verifier) verify(sig signaturePacket, content ...[]byte) error {
	kind, known := hashes[sig.hash]
	if !known {
		return fmt.Errorf("%w %d", errNoHash, sig.hash)
	}
	hash := kind.New()
	for _, part := range content {
		hash.Write(part)
	}
	hash.Write(sig.trailer)
	digest := hash.Sum(nil)

	if (v.algorithm == algorithmDSA) != (sig.algorithm == algorithmDSA) {
		return errDoesNotFit
	}
	if v.algorithm == algorithmDSA {
		return v.verifyDSA(sig, digest)
	}
	number := bytes.TrimLeft(sig.numbers[0], "\x00")
	size := len(v.numbers[0])
	// A genuine one has eight zeros at the start once in 2^64. Without this rule, a
	// small file could have many signatures that each take the full time.
	if len(number) > size || len(number) < size-8 {
		return errDoesNotFit
	}
	// PGP leaves out the zeros at the start.
	padded := make([]byte, size)
	copy(padded[size-len(number):], number)
	key := &rsa.PublicKey{N: new(big.Int).SetBytes(v.numbers[0]), E: int(new(big.Int).SetBytes(v.numbers[1]).Int64())}
	if rsa.VerifyPKCS1v15(key, kind, digest, padded) != nil {
		return errDoesNotFit
	}
	return nil
}

func (v verifier) verifyDSA(sig signaturePacket, digest []byte) error {
	number := func(data []byte) *big.Int { return new(big.Int).SetBytes(data) }
	key := &dsa.PublicKey{Parameters: dsa.Parameters{P: number(v.numbers[0]), Q: number(v.numbers[1]), G: number(v.numbers[2])}, Y: number(v.numbers[3])}
	// A longer hash is cut, and a shorter one is too weak for the key.
	size := key.Q.BitLen() / 8
	if len(digest) < size {
		return errDoesNotFit
	}
	one := big.NewInt(1)
	for _, n := range []*big.Int{key.G, key.Y} {
		// With 1 for either, anyone can make signatures.
		if n.Cmp(one) <= 0 || n.Cmp(key.P) >= 0 {
			return errDoesNotFit
		}
	}
	if !dsa.Verify(key, digest[:size], number(sig.numbers[0]), number(sig.numbers[1])) {
		return errDoesNotFit
	}
	return nil
}

// asSigned returns the form of the key in which signatures on keys sign it.
func (v verifier) asSigned() []byte {
	return append([]byte{0x99, byte(len(v.packet) >> 8), byte(len(v.packet))}, v.packet...)
}

// Check checks the signature of an article, given with CRLF line ends and
// without dot-stuffing, against keys, at the time now.
//
// The signature of a revoked key is bad. That of a key past its date is good, and
// the result says so: the operator decides which keys to use, and not their dates.
func Check(keys []Key, article []byte, now time.Time) Result {
	sig, text, err := signedMessage(article)
	if err != nil {
		return refused(err)
	}
	result := Result{Outcome: UnknownKey, Reason: "no key " + sig.packet.keyID}
	for i := range keys {
		// Two keys may have the same ID, as anyone can make a key with the ID of
		// one in the format of PGP 2.
		for signer := range keys[i].signers(sig.packet.keyID) {
			if result = keys[i].check(signer, sig.packet, text, now); result.Outcome == Good {
				return result
			}
		}
	}
	return result
}

// check checks a signature of text that names signer, which is the key or one of
// its subkeys.
func (k Key) check(signer *signer, sig signaturePacket, text []byte, now time.Time) Result {
	unchecked := func(format string, args ...any) Result {
		return Result{Outcome: Unchecked, Reason: fmt.Sprintf(format, args...)}
	}
	if signer.useless != nil {
		return unchecked("%v", signer.useless)
	}
	if sig.class == classText {
		text = withCRLF(text)
	}
	switch err := signer.verify(sig, text); {
	case errors.Is(err, errNoHash):
		return unchecked("%v of the signature", err)
	case err != nil:
		return Result{Outcome: Bad, Reason: "the signature does not fit the article"}
	case hashes[sig.hash] == crypto.MD5 && signer.packet[0] > 3:
		// Whoever has a newer key has a better hash too. A revocation counts with any.
		return unchecked("the signature uses MD5, which gonn takes only from keys of version 3 and older")
	case sig.critical != 0:
		return Result{Outcome: Bad, Reason: fmt.Sprintf("the signature has a condition of type %d, which gonn does not know", sig.critical)}
	case signer.revoked:
		return Result{Outcome: Bad, Reason: "the key is revoked"}
	case sig.ended(now):
		return Result{Outcome: Bad, Reason: "the signature is past its date"}
	case sig.created.Unix() <= 0:
		return unchecked("the signature does not say when it was made")
	case sig.created.Before(signer.created):
		return unchecked("the signature is older than its key")
	case signer.created.After(now):
		return unchecked("the key is from the future")
	case !signer.bound.IsZero() && !now.Before(signer.bound):
		return unchecked("the subkey no longer belongs to the key")
	}
	return Result{Outcome: Good, Fingerprint: k.Fingerprint, SignedAt: sig.created,
		KeyExpired: !signer.expires.IsZero() && !now.Before(signer.expires)}
}

// withCRLF gives the lines of a text the form in which a signature of class 01
// signs them: without blanks at the end, and with CRLF.
func withCRLF(text []byte) []byte {
	var out []byte
	for line := range bytes.Lines(text) {
		if content, ended := bytes.CutSuffix(line, []byte("\n")); ended {
			out = append(append(out, bytes.TrimRight(content, " \t\r")...), "\r\n"...)
		} else {
			out = append(out, line...)
		}
	}
	return out
}

// signer is a key or subkey and what the key says of it.
type signer struct {
	verifier
	// useless is why it cannot check a signature, or nil.
	useless error
	revoked bool
	expires time.Time // Zero for a key without an end.
	// bound is until when a subkey belongs to its key, zero without an end.
	bound time.Time
}

// signers yields the key and the subkeys with the long ID.
func (k Key) signers(keyID string) func(yield func(*signer) bool) {
	return func(yield func(*signer) bool) {
		for i := range k.parts {
			if k.parts[i].keyID == keyID && !yield(&k.parts[i]) {
				return
			}
		}
	}
}

// onKey is a signature that a key has made on itself, a name or a subkey.
type onKey struct {
	signaturePacket
	// name is the user ID before it, and subkey the index of the subkey in
	// Key.parts. Both are unset for one that comes before them.
	name   []byte
	subkey int
}

// settle finds out what the key says of itself and its subkeys. It needs parts,
// with the key first, own, and the IDs of the keys that have signed to revoke this
// one. Only signatures that the key has made count.
func (k *Key) settle(own []onKey, revokedBy []string) {
	key := &k.parts[0]
	if key.useless == nil && len(own) > maxOwnSignatures {
		key.useless = fmt.Errorf("the key has more than %d signatures of its own", maxOwnSignatures)
	}
	if key.useless == nil {
		k.settleKey(own, revokedBy)
	}
	k.Revoked, k.Expires = key.revoked, key.expires
	if key.useless != nil {
		for i := range k.parts {
			k.parts[i].useless = key.useless
		}
		return
	}
	for i := 1; i < len(k.parts); i++ {
		k.settleSubkey(i, own)
	}
}

// settleKey finds the revocation and the end of the key. As with GnuPG, a
// signature on the key itself sets the end before those on its names, and of
// these the newest does.
//
// A key that may be revoked, but gonn cannot find out, is useless.
func (k *Key) settleKey(own []onKey, revokedBy []string) {
	key := &k.parts[0]
	signed := key.asSigned()
	var direct, named onKey
	perName := map[string]onKey{}
	signs := false
	var doubt error
	var revokers []string
	for _, sig := range own {
		switch {
		case sig.class == classRevocation:
			// It counts for good, whatever its date and conditions.
			switch err := key.verify(sig.signaturePacket, signed); {
			case err == nil:
				key.revoked = true
			case errors.Is(err, errNoHash):
				doubt = fmt.Errorf("%w: %w", ErrMayBeRevoked, err)
			}
		case sig.critical != 0:
		case sig.class == classDirect:
			if key.verify(sig.signaturePacket, signed) != nil {
				continue
			}
			signs = signs || sig.lasts == 0
			revokers = append(revokers, sig.revokers...)
			if sig.keyLasts > 0 && !sig.created.Before(direct.created) {
				direct = sig
			}
		case sig.name != nil && (sig.class&^3 == classCertification || sig.class == classNameRevoked):
			if old, there := perName[string(sig.name)]; there && sig.created.Before(old.created) {
				continue
			}
			if key.verify(sig.signaturePacket, signed, sig.nameAsSigned()) == nil {
				signs = signs || sig.lasts == 0
				perName[string(sig.name)] = sig
			}
		}
	}
	if !signs {
		// GnuPG takes no such key either, and all but one of the ISC's have
		// such a signature.
		key.useless = errors.New("the key has signed neither itself nor a name in it")
		return
	}
	for _, id := range revokedBy {
		// A keyring rarely has the other key, so gonn does not check with it.
		if slices.Contains(revokers, id) {
			doubt = fmt.Errorf("%w by the key %s", ErrMayBeRevoked, id)
		}
	}
	if !key.revoked && doubt != nil {
		key.useless = doubt
		return
	}
	for _, sig := range perName {
		// Of two from the same second, the one with the earlier end counts.
		sooner := sig.created.Equal(named.created) && sig.keyLasts > 0 && (named.keyLasts == 0 || sig.keyLasts < named.keyLasts)
		if sig.class != classNameRevoked && (sig.created.After(named.created) || sooner) {
			named = sig
		}
	}
	switch {
	case direct.keyLasts > 0:
		key.expires = key.created.Add(direct.keyLasts)
	case named.keyLasts > 0:
		key.expires = key.created.Add(named.keyLasts)
	}
}

// nameAsSigned returns the form of the name in which the signature signs it.
func (s onKey) nameAsSigned() []byte {
	if len(s.trailer) == 5 { // Version 3.
		return s.name
	}
	size := len(s.name)
	return append([]byte{0xb4, byte(size >> 24), byte(size >> 16), byte(size >> 8), byte(size)}, s.name...)
}

// settleSubkey finds out whether the subkey may sign for the key. Anyone can put
// the subkey of somebody else into their key, and any subkey into the copy of a
// key. So both must have signed that they belong together.
func (k *Key) settleSubkey(index int, own []onKey) {
	key, subkey := &k.parts[0], &k.parts[index]
	if subkey.useless != nil {
		return
	}
	signed := [][]byte{key.asSigned(), subkey.asSigned()}
	var binding *onKey
	var doubt error
	for i, sig := range own {
		if sig.subkey != index {
			continue
		}
		err := key.verify(sig.signaturePacket, signed...)
		switch {
		case errors.Is(err, errNoHash) && sig.class == classSubkeyRevoked:
			doubt = fmt.Errorf("the subkey may be revoked: %w", err)
		case err != nil:
		case sig.class == classSubkeyRevoked:
			subkey.revoked = true
		case sig.class == classBinding && sig.critical == 0 && (binding == nil || !sig.created.Before(binding.created)):
			binding = &own[i]
		}
	}
	subkey.revoked = subkey.revoked || key.revoked
	switch {
	case !subkey.revoked && doubt != nil:
		subkey.useless = doubt
		return
	case binding == nil:
		subkey.useless = errors.New("the key has not signed the subkey")
		return
	case binding.hasFlags && !binding.forSigning:
		subkey.useless = errors.New("the subkey is not for signing")
		return
	}
	back := slices.IndexFunc(binding.back[:min(len(binding.back), maxBack)], func(body []byte) bool {
		sig, err := parseSignaturePacket(body)
		return err == nil && sig.class == classBack && sig.critical == 0 && sig.lasts == 0 && subkey.verify(sig, signed...) == nil
	})
	if back < 0 {
		subkey.useless = errors.New("the subkey has not signed the key")
		return
	}
	if binding.lasts > 0 {
		subkey.bound = binding.created.Add(binding.lasts)
	}
	if binding.keyLasts > 0 {
		subkey.expires = subkey.created.Add(binding.keyLasts)
	}
	if !key.expires.IsZero() && (subkey.expires.IsZero() || key.expires.Before(subkey.expires)) {
		subkey.expires = key.expires
	}
}
