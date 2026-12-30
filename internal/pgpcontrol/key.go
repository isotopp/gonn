package pgpcontrol

import (
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxKeyBytes bounds a file with a public key. Keys with the signatures
	// of many people have some ten KiB.
	MaxKeyBytes = 256 << 10
	// MaxKeyringBytes bounds a keyring.
	MaxKeyringBytes = 4 << 20
	// maxUserID is the longest user ID that GnuPG 1.4 reads, in bytes.
	maxUserID = 2048
	// shownUserID is how much of a user ID is shown, in characters.
	shownUserID = 100
)

// ErrSecretKey is the refusal of a file with a secret key.
var ErrSecretKey = errors.New("it has a secret key, which belongs to its owner alone; export the public key only")

// Key is a public key.
type Key struct {
	// Fingerprint has 40 hexadecimal digits in upper case, or 32 for a key
	// in the format of PGP 2.
	Fingerprint string
	// ID is the long key ID, the last 16 digits of the fingerprint. A key in
	// the format of PGP 2 has one of its own.
	ID string
	// SubkeyIDs are the long key IDs of the subkeys, which may sign too. That
	// the key has signed them is not checked.
	SubkeyIDs []string
	// Algorithm is RSA or DSA, and Bits the size of the key.
	Algorithm string
	Bits      int
	// Type is both of them, such as "RSA 4096". It matters most for
	// a key in the format of PGP 2: anyone can make another one with the same
	// fingerprint, but not of the same size.
	Type    string
	Created time.Time
	// UserIDs are the names in the key, made safe to print. Anyone can put
	// any name into a key.
	UserIDs []string
	// Data are the packets of the key in the form of a keyring, so that
	// joined Data make up a keyring.
	Data []byte
}

// ParseKeyFile reads the one public key in a file, armored as text or not.
// Text around the armor is ignored. It refuses a file with a secret key, with
// no key or more than one, and a key that GnuPG 1.4 cannot check with.
func ParseKeyFile(data []byte) (Key, error) {
	if len(data) > MaxKeyBytes {
		return Key{}, fmt.Errorf("it is larger than %d KiB", MaxKeyBytes>>10)
	}
	// The first byte of a packet has the high bit set, which ASCII has not.
	if len(data) == 0 || data[0] < 0x80 {
		var err error
		if data, err = dearmor(data); err != nil {
			return Key{}, err
		}
	}
	keys, err := ParseKeyring(data)
	switch {
	case err != nil:
		return Key{}, err
	case len(keys) == 0:
		return Key{}, errors.New("it has no public key")
	case len(keys) > 1:
		var list strings.Builder
		for _, key := range keys {
			fmt.Fprintf(&list, "\n  %s %s", key.Fingerprint, strings.Join(key.UserIDs, ", "))
		}
		return Key{}, fmt.Errorf("it has %d keys; put the one you want into a file of its own:%s", len(keys), list.String())
	}
	return keys[0], nil
}

const (
	armorBegin = "-----BEGIN PGP "
	armorEnd   = "-----END PGP "
	publicKey  = "PUBLIC KEY BLOCK-----"
)

// dearmor returns the joined contents of all armored public keys in text
// (RFC 4880 §6.2).
func dearmor(text []byte) ([]byte, error) {
	var data []byte
	lines := strings.Split(string(text), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\r")
	}
	for i := 0; i < len(lines); i++ {
		kind, begins := strings.CutPrefix(lines[i], armorBegin)
		if !begins {
			continue
		}
		if strings.HasPrefix(kind, "PRIVATE KEY") || strings.HasPrefix(kind, "SECRET KEY") {
			return nil, ErrSecretKey
		}
		if kind != publicKey {
			continue
		}
		// Headers such as Version come first, then an empty line.
		for i++; i < len(lines) && lines[i] != ""; i++ {
			if strings.HasPrefix(lines[i], "-----") {
				return nil, errors.New("its armor has no empty line after the headers")
			}
		}
		var encoded strings.Builder
		checksum := ""
		for i++; i < len(lines) && !strings.HasPrefix(lines[i], "-----"); i++ {
			if sum, ok := strings.CutPrefix(lines[i], "="); ok && checksum == "" {
				checksum = sum
				continue
			}
			if checksum != "" && lines[i] != "" {
				return nil, errors.New("its armor goes on after the checksum")
			}
			encoded.WriteString(lines[i])
		}
		if i >= len(lines) || lines[i] != armorEnd+publicKey {
			return nil, errors.New("its armor has no end")
		}
		block, err := base64.StdEncoding.DecodeString(encoded.String())
		if err != nil {
			return nil, errors.New("its armor is damaged")
		}
		if checksum != "" {
			sum, err := base64.StdEncoding.DecodeString(checksum)
			if err != nil || !bytes.Equal(sum, crc24(block)) {
				return nil, errors.New("its armor is damaged: the checksum is wrong")
			}
		}
		data = append(data, block...)
	}
	return data, nil
}

// crc24 is the checksum of an armor (RFC 4880 §6.1).
func crc24(data []byte) []byte {
	crc := uint32(0xb704ce)
	for _, b := range data {
		crc ^= uint32(b) << 16
		for range 8 {
			crc <<= 1
			if crc&0x1000000 != 0 {
				crc ^= 0x1864cfb
			}
		}
	}
	return []byte{byte(crc >> 16), byte(crc >> 8), byte(crc)}
}

// The packets that a public key consists of, and those of secret keys (RFC
// 4880 §4.3).
const (
	tagSignature    = 2
	tagSecretKey    = 5
	tagPublicKey    = 6
	tagSecretSubkey = 7
	tagTrust        = 12
	tagUserID       = 13
	tagPublicSubkey = 14
	tagAttribute    = 17
)

// The algorithms that GnuPG 1.4 checks signatures with (RFC 4880 §9.1).
const (
	algorithmRSA     = 1
	algorithmRSASign = 3
	algorithmDSA     = 17
)

// ParseKeyring reads the public keys in a keyring that is not armored. It
// drops what GnuPG notes there about trust, and photos with their signatures.
// Anything else that does not belong to a public key is refused.
//
// It does not check the signatures in a key. GnuPG does, each time it uses the
// key: a subkey that the key itself has not signed does not count.
func ParseKeyring(data []byte) ([]Key, error) {
	var keys []Key
	photo := false
	for len(data) > 0 {
		tag, body, size, err := nextPacket(data)
		if err != nil {
			return nil, err
		}
		packet := data[:size]
		data = data[size:]
		switch tag {
		case tagSecretKey, tagSecretSubkey:
			return nil, ErrSecretKey
		case tagPublicKey:
			key, err := parsePublicKey(body)
			if err != nil {
				return nil, err
			}
			keys = append(keys, key)
		case tagTrust, tagAttribute, tagSignature, tagUserID, tagPublicSubkey:
			if len(keys) == 0 {
				return nil, errors.New("it does not start with a public key")
			}
		default:
			return nil, fmt.Errorf("it has a packet of type %d, which is no part of a public key", tag)
		}
		if tag != tagTrust && tag != tagSignature {
			photo = tag == tagAttribute
		}
		if tag == tagTrust || photo {
			continue
		}
		key := &keys[len(keys)-1]
		if tag == tagUserID {
			if len(body) > maxUserID {
				return nil, fmt.Errorf("key %s has a user ID of %d bytes", key.Fingerprint, len(body))
			}
			key.UserIDs = append(key.UserIDs, printableName(body))
		}
		if tag == tagPublicSubkey {
			key.SubkeyIDs = append(key.SubkeyIDs, subkeyID(body))
		}
		key.Data = append(key.Data, packet...)
	}
	for _, key := range keys {
		if len(key.UserIDs) == 0 {
			return nil, fmt.Errorf("key %s has no user ID", key.Fingerprint)
		}
	}
	return keys, nil
}

var errCutShort = errors.New("it is damaged: a packet is cut short")

// nextPacket reads the first packet of data: its type, its contents and its
// size with the header (RFC 4880 §4.2). A packet must give its length; those
// that do not are for messages.
func nextPacket(data []byte) (tag int, body []byte, size int, err error) {
	header := data[0]
	if header&0x80 == 0 {
		return 0, nil, 0, errors.New("it is not a PGP key, or damaged")
	}
	rest := data[1:]
	var width, length int
	if header&0x40 == 0 {
		tag = int(header >> 2 & 0x0f)
		if header&3 == 3 {
			return 0, nil, 0, errors.New("it has a packet without a length")
		}
		width = 1 << (header & 3)
	} else {
		tag = int(header & 0x3f)
		if len(rest) == 0 {
			return 0, nil, 0, errCutShort
		}
		switch first := rest[0]; {
		case first < 192:
			width = 1
		case first < 224:
			if len(rest) < 2 {
				return 0, nil, 0, errCutShort
			}
			rest, length = rest[2:], (int(first)-192)<<8+int(rest[1])+192
		case first < 255:
			return 0, nil, 0, errors.New("it has a packet without a length")
		default:
			rest, width = rest[1:], 4
		}
	}
	if len(rest) < width {
		return 0, nil, 0, errCutShort
	}
	for _, b := range rest[:width] {
		length = length<<8 | int(b)
	}
	rest = rest[width:]
	if length < 0 || length > len(rest) {
		return 0, nil, 0, errCutShort
	}
	return tag, rest[:length], len(data) - len(rest) + length, nil
}

// parsePublicKey reads the contents of a public key packet (RFC 4880 §5.5.2).
func parsePublicKey(body []byte) (Key, error) {
	if len(body) < 6 {
		return Key{}, errCutShort
	}
	version, created, rest := body[0], binary.BigEndian.Uint32(body[1:]), body[5:]
	switch version {
	case 2, 3:
		// Two bytes say after how many days the key ends.
		if len(rest) < 3 {
			return Key{}, errCutShort
		}
		rest = rest[2:]
	case 4:
	default:
		return Key{}, fmt.Errorf("it has a key of version %d, which GnuPG 1.4 cannot read", version)
	}
	algorithm := rest[0]
	name, count := "RSA", 2
	switch {
	case algorithm == algorithmRSA || algorithm == algorithmRSASign:
	case algorithm == algorithmDSA && version == 4:
		name, count = "DSA", 4
	default:
		return Key{}, fmt.Errorf("it has a key with algorithm %d; GnuPG 1.4 checks the signatures of RSA and DSA keys only", algorithm)
	}
	numbers, err := readNumbers(rest[1:], count)
	if err != nil {
		return Key{}, err
	}
	size := bitLength(numbers[0])
	key := Key{
		Algorithm: name, Bits: size, Type: fmt.Sprintf("%s %d", name, size),
		Created: time.Unix(int64(created), 0).UTC(),
	}
	if version == 4 {
		key.Fingerprint = fingerprint4(body)
		key.ID = key.Fingerprint[24:]
		return key, nil
	}
	modulus := numbers[0]
	if len(modulus) < 8 {
		return Key{}, errCutShort
	}
	key.Fingerprint = fmt.Sprintf("%X", md5.Sum(bytes.Join(numbers, nil)))
	key.ID = fmt.Sprintf("%X", modulus[len(modulus)-8:])
	return key, nil
}

// fingerprint4 is the fingerprint of a key or subkey of version 4 (RFC 4880
// §12.2).
func fingerprint4(body []byte) string {
	hash := sha1.New()
	hash.Write([]byte{0x99, byte(len(body) >> 8), byte(len(body))})
	hash.Write(body)
	return fmt.Sprintf("%X", hash.Sum(nil))
}

// subkeyID returns the key ID of a subkey. One of version 4 has an ID whatever
// its algorithm; many are for encryption. Any other that gonn cannot read has
// none: GnuPG 1.4 cannot check with it either.
func subkeyID(body []byte) string {
	if len(body) > 0 && body[0] == 4 {
		return fingerprint4(body)[24:]
	}
	key, err := parsePublicKey(body)
	if err != nil {
		return ""
	}
	return key.ID
}

// readNumbers reads the count numbers that data consists of (RFC 4880 §3.2).
func readNumbers(data []byte, count int) ([][]byte, error) {
	numbers := make([][]byte, count)
	for i := range numbers {
		if len(data) < 2 {
			return nil, errCutShort
		}
		length := int(binary.BigEndian.Uint16(data))
		size := (length + 7) / 8
		if data = data[2:]; len(data) < size {
			return nil, errCutShort
		}
		numbers[i] = data[:size]
		// GnuPG reads the number and not its length, so the two must agree
		// for both to see the same fingerprint.
		if length == 0 || bitLength(numbers[i]) != length {
			return nil, errors.New("it is damaged: a number in a key has the wrong length")
		}
		data = data[size:]
	}
	if len(data) > 0 {
		return nil, errors.New("it is damaged: a key has more than its numbers")
	}
	return numbers, nil
}

func bitLength(number []byte) int {
	return len(number)*8 - bits.LeadingZeros8(number[0])
}

// printableName makes a user ID safe to print: one line, without control
// characters and those that change the direction of writing, and not long. A
// byte that is not UTF-8 may be Latin-1, which PGP 2 allowed, and is not
// guessed at.
func printableName(id []byte) string {
	var name strings.Builder
	shown := 0
	for len(id) > 0 {
		if shown == shownUserID {
			name.WriteString("...")
			break
		}
		r, size := utf8.DecodeRune(id)
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			r = '?'
		}
		name.WriteRune(r)
		id = id[size:]
		shown++
	}
	return name.String()
}
