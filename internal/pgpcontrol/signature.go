package pgpcontrol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// maxNumberBits bounds a number in a signature, as GnuPG 1.4 does.
const maxNumberBits = 16384

// errOtherAlgorithm is the error for a signature that no key can have made that
// GnuPG 1.4 can use, and so none of a site.
var errOtherAlgorithm = errors.New("the signature is not of RSA or DSA, so no key here can have made it")

// readSignaturePacket reads the long ID of the key that a signature names.
// data must be what a detached signature of a document is: one signature
// packet and nothing else, of a length that it gives, with contents that fill
// it exactly (RFC 4880 §5.2).
//
// GnuPG unpacks and follows whatever it is given, so everything else is refused
// here: a compressed packet of some hundred bytes can keep it busy for minutes.
// Several signatures are refused too. GnuPG would check each, and no message
// with more than one counts (judge).
func readSignaturePacket(data []byte) (keyID string, err error) {
	if len(data) == 0 {
		return "", errors.New("X-PGP-Sig has no signature")
	}
	tag, body, size, err := nextPacket(data)
	switch {
	case err != nil:
		return "", errors.New("the signature in X-PGP-Sig is no complete packet")
	case tag != tagSignature:
		return "", fmt.Errorf("X-PGP-Sig has a packet of type %d, not a signature", tag)
	case size != len(data):
		return "", errors.New("X-PGP-Sig has more than one signature")
	}
	malformed := errors.New("the signature in X-PGP-Sig is malformed")
	if len(body) == 0 {
		return "", malformed
	}
	var class, algorithm byte
	var rest []byte
	switch version := body[0]; version {
	case 2, 3:
		// The length of what is signed besides the text, which is 5, the class,
		// the time, the key ID, the algorithms of the key and the hash, and the
		// first two bytes of the hash.
		if len(body) < 19 || body[1] != 5 {
			return "", malformed
		}
		class, keyID, algorithm, rest = body[2], fmt.Sprintf("%X", body[7:15]), body[15], body[19:]
	case 4:
		// The class, the algorithms, two areas of subpackets with their
		// lengths, and the first two bytes of the hash.
		if len(body) < 4 {
			return "", malformed
		}
		class, algorithm = body[1], body[2]
		signed, after, ok := cutArea(body[4:])
		if !ok {
			return "", malformed
		}
		unsigned, after, ok := cutArea(after)
		if !ok || len(after) < 2 {
			return "", malformed
		}
		rest = after[2:]
		// GnuPG takes the first key ID, and one that is signed before others.
		inSigned, ok := issuer(signed)
		inUnsigned, ok2 := issuer(unsigned)
		if !ok || !ok2 {
			return "", malformed
		}
		if inSigned == nil {
			inSigned = inUnsigned
		}
		keyID = fmt.Sprintf("%016X", inSigned)
	default:
		return "", fmt.Errorf("X-PGP-Sig has a signature of version %d, which GnuPG 1.4 cannot read", version)
	}
	if class != 0 && class != 1 {
		return "", fmt.Errorf("X-PGP-Sig has a signature of class %02x, which is not for a text", class)
	}
	numbers := 1
	switch algorithm {
	case algorithmRSA, algorithmRSASign:
	case algorithmDSA:
		numbers = 2
	default:
		return keyID, errOtherAlgorithm
	}
	for range numbers {
		if len(rest) < 2 {
			return "", malformed
		}
		length := int(binary.BigEndian.Uint16(rest))
		size := 2 + (length+7)/8
		if length > maxNumberBits || size > len(rest) {
			return "", malformed
		}
		rest = rest[size:]
	}
	if len(rest) > 0 {
		return "", malformed
	}
	return keyID, nil
}

// cutArea cuts an area of subpackets off data, which starts with its length.
func cutArea(data []byte) (area, after []byte, ok bool) {
	if len(data) < 2 {
		return nil, nil, false
	}
	length := int(binary.BigEndian.Uint16(data))
	data = data[2:]
	if length > len(data) {
		return nil, nil, false
	}
	return data[:length], data[length:], true
}

// issuer returns the key ID in an area of subpackets, nil without one. ok is
// false if a subpacket is cut short (RFC 4880 §5.2.3.1).
func issuer(area []byte) (id []byte, ok bool) {
	const typeIssuer = 16
	for len(area) > 0 {
		length, header := int(area[0]), 1
		switch {
		case length == 255:
			if header = 5; len(area) < header {
				return nil, false
			}
			long := binary.BigEndian.Uint32(area[1:])
			if long > uint32(len(area)) {
				return nil, false
			}
			length = int(long)
		case length >= 192:
			if header = 2; len(area) < header {
				return nil, false
			}
			length = (length-192)<<8 + int(area[1]) + 192
		}
		if area = area[header:]; length == 0 || length > len(area) {
			return nil, false
		}
		// The high bit of the type says that the reader must understand it.
		if area[0]&0x7f == typeIssuer && id == nil {
			if length != 9 {
				return nil, false
			}
			id = bytes.Clone(area[1:length])
		}
		area = area[length:]
	}
	return id, true
}
