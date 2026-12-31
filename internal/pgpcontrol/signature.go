package pgpcontrol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"time"
)

// The classes of signatures (RFC 4880 §5.2.1).
const (
	classBinary        = 0x00
	classText          = 0x01
	classCertification = 0x10 // The first of four, up to 0x13.
	classBinding       = 0x18
	classBack          = 0x19
	classDirect        = 0x1f
	classRevocation    = 0x20
	classSubkeyRevoked = 0x28
	classNameRevoked   = 0x30
)

// maxNumberBits bounds a number in a signature, as GnuPG 1.4 does.
const maxNumberBits = 16384

// errOtherAlgorithm is the error for a signature that no key can have made that
// gonn takes, and so none of a site.
var errOtherAlgorithm = errors.New("the signature is not of RSA or DSA, so no key here can have made it")

// noKeyID is the key ID of a signature that names no key.
const noKeyID = "0000000000000000"

// signaturePacket is what a signature packet says (RFC 4880 §5.2).
type signaturePacket struct {
	class, algorithm, hash byte
	// keyID is the long ID of the key that the signature names. For version 4
	// that may be in the part that is not signed: it only helps to find the key.
	keyID string
	// created is when the signer's clock said that it was made, zero if the
	// signed part does not say.
	created time.Time
	// trailer is what is hashed after the text or the key that is signed.
	trailer []byte
	numbers [][]byte

	// The rest is of version 4, and from the signed part.

	// lasts is how long the signature counts, keyLasts how long the key does
	// after it was made. Zero means without end.
	lasts, keyLasts time.Duration
	// hasFlags is whether the packet says what the key is for, and forSigning
	// whether that is to sign.
	hasFlags, forSigning bool
	// revokers are the long IDs of the keys that may revoke this one.
	revokers []string
	// critical is the type of a part that the reader must understand and gonn
	// does not, or 0.
	critical byte
	// back holds the signatures by a subkey that are in this one, as packets
	// without their headers. They need no signature to be believed, so they
	// may come from the part that is not signed.
	back [][]byte
}

// readSignaturePacket reads a signature of a control message. data must be what
// a detached signature of a document is: one signature packet and nothing else,
// of a length that it gives, with contents that fill it exactly.
//
// Everything else is refused, such as compressed packets and several
// signatures, of which pgpverify makes none.
func readSignaturePacket(data []byte) (signaturePacket, error) {
	if len(data) == 0 {
		return signaturePacket{}, errors.New("X-PGP-Sig has no signature")
	}
	tag, body, size, err := nextPacket(data)
	switch {
	case err != nil:
		return signaturePacket{}, errors.New("the signature in X-PGP-Sig is no complete packet")
	case tag != tagSignature:
		return signaturePacket{}, fmt.Errorf("X-PGP-Sig has a packet of type %d, not a signature", tag)
	case size != len(data):
		return signaturePacket{}, errors.New("X-PGP-Sig has more than one signature")
	}
	sig, err := parseSignaturePacket(body)
	switch {
	case errors.Is(err, errOtherAlgorithm) && sig.class <= classText:
		return sig, err
	case err != nil && !errors.Is(err, errOtherAlgorithm):
		return signaturePacket{}, fmt.Errorf("the signature in X-PGP-Sig %w", err)
	case sig.class > classText:
		return signaturePacket{}, fmt.Errorf("X-PGP-Sig has a signature of class %02x, which is not for a text", sig.class)
	}
	return sig, nil
}

var errMalformed = errors.New("is malformed")

// parseSignaturePacket reads the contents of a signature packet of any class.
// With errOtherAlgorithm, sig has all but the numbers.
func parseSignaturePacket(body []byte) (sig signaturePacket, err error) {
	if len(body) == 0 {
		return sig, errMalformed
	}
	var rest []byte
	switch version := body[0]; version {
	case 2, 3:
		// The length of what is signed besides the text, which is 5, the class,
		// the time, the key ID, the algorithms of the key and the hash, and the
		// first two bytes of the hash.
		if len(body) < 19 || body[1] != 5 {
			return sig, errMalformed
		}
		sig = signaturePacket{class: body[2], created: unixTime(body[3:]), keyID: fmt.Sprintf("%X", body[7:15]),
			algorithm: body[15], hash: body[16], trailer: body[2:7]}
		rest = body[19:]
	case 4:
		if sig, rest, err = parseVersion4(body); err != nil {
			return sig, err
		}
	default:
		return sig, fmt.Errorf("has the version %d, which gonn cannot read", version)
	}
	count := 1
	switch sig.algorithm {
	case algorithmRSA, algorithmRSASign:
	case algorithmDSA:
		count = 2
	default:
		return sig, errOtherAlgorithm
	}
	for range count {
		if len(rest) < 2 {
			return sig, errMalformed
		}
		length := int(binary.BigEndian.Uint16(rest))
		size := 2 + (length+7)/8
		if length > maxNumberBits || size > len(rest) {
			return sig, errMalformed
		}
		sig.numbers = append(sig.numbers, rest[2:size])
		rest = rest[size:]
	}
	if len(rest) > 0 {
		return sig, errMalformed
	}
	return sig, nil
}

// parseVersion4 reads the part of a signature of version 4 before its numbers:
// the class, the algorithms, two areas of subpackets with their lengths, of
// which the first is signed, and the first two bytes of the hash.
func parseVersion4(body []byte) (sig signaturePacket, rest []byte, err error) {
	if len(body) < 4 {
		return sig, nil, errMalformed
	}
	sig = signaturePacket{class: body[1], algorithm: body[2], hash: body[3]}
	signed, after, ok := cutArea(body[4:])
	if !ok {
		return sig, nil, errMalformed
	}
	hashed := body[:len(body)-len(after)]
	unsigned, after, ok := cutArea(after)
	if !ok || len(after) < 2 {
		return sig, nil, errMalformed
	}
	sig.trailer = binary.BigEndian.AppendUint32(append(bytes.Clone(hashed), 4, 0xff), uint32(len(hashed)))

	parts, ok := subpackets(signed)
	others, ok2 := subpackets(unsigned)
	if !ok || !ok2 {
		return sig, nil, errMalformed
	}
	var issuer []byte
	for _, part := range parts {
		if !sig.take(part) {
			return sig, nil, errMalformed
		}
	}
	// The first key ID counts, and one that is signed before others. A program may
	// give the fingerprint alone, which ends with the ID.
	var byFingerprint []byte
	for _, part := range append(parts, others...) {
		switch part.kind {
		case partIssuer:
			if issuer != nil {
				continue
			}
			if len(part.data) != 8 {
				return sig, nil, errMalformed
			}
			issuer = part.data
		case partFingerprint:
			if byFingerprint == nil && len(part.data) == 21 && part.data[0] == 4 {
				byFingerprint = part.data[13:]
			}
		case partSignature:
			sig.back = append(sig.back, part.data)
		}
	}
	if issuer == nil {
		issuer = byFingerprint
	}
	if sig.keyID = fmt.Sprintf("%X", issuer); issuer == nil {
		sig.keyID = noKeyID
	}
	return sig, after[2:], nil
}

// The subpackets that gonn uses (RFC 4880 §5.2.3.1).
const (
	partCreated   = 2
	partLasts     = 3
	partKeyLasts  = 9
	partRevoker   = 12
	partIssuer    = 16
	partKeyFlags  = 27
	partSignature = 32
	// The version of the signer's key and its fingerprint (RFC 9580 §5.2.3.35).
	partFingerprint = 33
)

// harmless are the subpackets that change nothing for gonn if it does not
// understand them, although they are marked as critical: preferences, a link and
// a name.
var harmless = []byte{4, 5, 6, 7, 11, 21, 22, 23, 24, 25, 26, 28, 29, 30, 33}

type subpacket struct {
	kind     byte
	critical bool
	data     []byte
}

// take keeps what a signed subpacket says. It returns false for a malformed one.
// If one is there twice, the last counts.
func (s *signaturePacket) take(part subpacket) bool {
	switch part.kind {
	case partCreated, partLasts, partKeyLasts:
		if len(part.data) != 4 {
			return false
		}
		switch seconds := time.Duration(binary.BigEndian.Uint32(part.data)) * time.Second; part.kind {
		case partCreated:
			s.created = unixTime(part.data)
		case partLasts:
			s.lasts = seconds
		default:
			s.keyLasts = seconds
		}
	case partKeyFlags:
		s.hasFlags = true
		s.forSigning = len(part.data) > 0 && part.data[0]&2 != 0
	case partRevoker:
		// A class, an algorithm and a fingerprint, which ends with the ID.
		if len(part.data) < 10 {
			return false
		}
		s.revokers = append(s.revokers, fmt.Sprintf("%X", part.data[len(part.data)-8:]))
	case partIssuer, partSignature:
	default:
		if part.critical && !slices.Contains(harmless, part.kind) {
			s.critical = part.kind
		}
	}
	return true
}

func unixTime(data []byte) time.Time {
	return time.Unix(int64(binary.BigEndian.Uint32(data)), 0).UTC()
}

// ended reports whether the signature is past its date.
func (s signaturePacket) ended(now time.Time) bool {
	return s.lasts > 0 && !now.Before(s.created.Add(s.lasts))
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

// subpackets reads an area of subpackets. ok is false if one is cut short.
func subpackets(area []byte) (parts []subpacket, ok bool) {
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
		parts = append(parts, subpacket{kind: area[0] & 0x7f, critical: area[0]&0x80 != 0, data: area[1:length]})
		area = area[length:]
	}
	return parts, true
}
