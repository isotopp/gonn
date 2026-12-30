package pgpcontrol

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
)

// Join adds to a key what the owner has published in another copy of it: user IDs,
// subkeys, and signatures such as a revocation or a new end. It takes nothing away, so
// an old copy cannot bring back a key that is revoked. The result has the Data of
// key if the copy has nothing new.
//
// Only what the key itself has signed is added. The copy may come from anyone, and
// could else fill the key up, so that no later revocation fits.
//
// It refuses the copy if the two are not the same key, or if gonn could not use
// the copy or the result.
func (k Key) Join(other Key) (Key, error) {
	if !bytes.Equal(k.parts[0].packet, other.parts[0].packet) {
		return Key{}, errors.New("it is another key")
	}
	// Such as for a signature that may be a revocation, and cannot be checked.
	if err := other.Unusable(); err != nil {
		return Key{}, err
	}
	joined, err := splitKey(k.Data)
	if err != nil {
		return Key{}, err
	}
	added, err := splitKey(other.Data)
	if err != nil {
		return Key{}, err
	}
	for _, section := range added {
		genuine := k.genuine(section)
		same := func(known keySection) bool { return known.tag == section.tag && bytes.Equal(known.body, section.body) }
		if at := slices.IndexFunc(joined, same); at >= 0 {
			known := k.genuine(joined[at])
			for signed, signature := range genuine.each() {
				if !known.has(signed) {
					joined[at].signatures = append(joined[at].signatures, signature)
				}
			}
			continue
		}
		if len(genuine.signatures) == 0 {
			continue
		}
		section.signatures = genuine.signatures
		at := len(joined)
		if section.tag == tagUserID { // They come before the subkeys (RFC 4880 §11.1).
			if first := slices.IndexFunc(joined, func(known keySection) bool { return known.tag == tagPublicSubkey }); first >= 0 {
				at = first
			}
		}
		joined = slices.Insert(joined, at, section)
	}
	var data []byte
	for _, section := range joined {
		data = append(data, section.packet...)
		for _, signature := range section.signatures {
			data = append(data, signature.packet...)
		}
	}
	if len(data) > MaxKeyBytes {
		return Key{}, fmt.Errorf("with all of its parts, the key would be larger than %d KiB", MaxKeyBytes>>10)
	}
	keys, err := ParseKeyring(data)
	if err != nil {
		return Key{}, err
	}
	if len(keys) != 1 {
		return Key{}, fmt.Errorf("it has %d keys", len(keys))
	}
	return keys[0], keys[0].Unusable()
}

// keySection is the key, a user ID or a subkey, with the signatures behind it.
type keySection struct {
	keyPacket
	tag        int
	signatures []keyPacket
}

// keyPacket is a packet, and its contents without the header. A copy may have
// another form of the header.
type keyPacket struct{ packet, body []byte }

// genuineSignatures are signatures that the key has made, each once, and what each
// signs beside the section. The rest of a signature is not signed, so anyone can
// make many forms of one.
type genuineSignatures struct {
	signed     [][]byte
	signatures []keyPacket
}

func (g genuineSignatures) has(signed []byte) bool {
	return slices.ContainsFunc(g.signed, func(known []byte) bool { return bytes.Equal(known, signed) })
}

func (g genuineSignatures) each() func(yield func([]byte, keyPacket) bool) {
	return func(yield func([]byte, keyPacket) bool) {
		for i, signed := range g.signed {
			if !yield(signed, g.signatures[i]) {
				return
			}
		}
	}
}

// genuine returns the signatures behind a section that the key has made on it.
func (k Key) genuine(section keySection) (found genuineSignatures) {
	key := k.parts[0]
	for _, signature := range section.signatures {
		sig, err := parseSignaturePacket(signature.body)
		if err != nil || sig.keyID != k.ID && sig.keyID != noKeyID || found.has(sig.trailer) {
			continue
		}
		content := [][]byte{key.asSigned()}
		switch {
		case sig.class == classRevocation || sig.class == classDirect: // On the key, wherever it stands.
		case section.tag == tagUserID && (sig.class&^3 == classCertification || sig.class == classNameRevoked):
			content = append(content, onKey{signaturePacket: sig, name: section.body}.nameAsSigned())
		case section.tag == tagPublicSubkey && (sig.class == classBinding || sig.class == classSubkeyRevoked):
			content = append(content, verifier{packet: section.body}.asSigned())
		default:
			continue
		}
		if key.verify(sig, content...) == nil {
			found.signed = append(found.signed, sig.trailer)
			found.signatures = append(found.signatures, signature)
		}
	}
	return found
}

// splitKey takes apart the Data of a key.
func splitKey(data []byte) (sections []keySection, err error) {
	for len(data) > 0 {
		tag, body, size, err := nextPacket(data)
		if err != nil {
			return nil, err
		}
		packet := keyPacket{packet: data[:size], body: body}
		data = data[size:]
		if tag == tagSignature && len(sections) > 0 {
			last := &sections[len(sections)-1]
			last.signatures = append(last.signatures, packet)
			continue
		}
		sections = append(sections, keySection{keyPacket: packet, tag: tag})
	}
	return sections, nil
}
