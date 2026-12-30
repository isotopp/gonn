package pgpcontrol

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
)

// Join adds to a key what another copy of it has: user IDs, subkeys, and
// signatures such as a revocation or a new end. It takes nothing away, so an old
// copy cannot bring back a key that is revoked. The result has the Data of key if
// the copy has nothing new.
//
// It refuses the copy if the two are not the same key, or if gonn could not use
// the result.
func (k Key) Join(other Key) (Key, error) {
	if !bytes.Equal(k.parts[0].packet, other.parts[0].packet) {
		return Key{}, errors.New("it is another key")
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
		same := func(known keySection) bool { return known.tag == section.tag && bytes.Equal(known.body, section.body) }
		if at := slices.IndexFunc(joined, same); at >= 0 {
			joined[at].add(section.signatures)
			continue
		}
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

// add adds the signatures that the section does not have.
func (s *keySection) add(signatures []keyPacket) {
	known := map[string]bool{}
	for _, signature := range s.signatures {
		known[string(signature.body)] = true
	}
	for _, signature := range signatures {
		if !known[string(signature.body)] {
			known[string(signature.body)] = true
			s.signatures = append(s.signatures, signature)
		}
	}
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
