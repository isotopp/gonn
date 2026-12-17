package articletext

import "bytes"

// unpacked takes the bytes that a transfer encoding gives. It keeps at most
// limit of them, or only counts them when it has no use for them.
type unpacked struct {
	content []byte
	size    int
	limit   int
	discard bool
}

// add adds a byte. It reports false when there is no room for it.
func (u *unpacked) add(c byte) bool {
	if u.size >= u.limit {
		return false
	}
	u.size++
	if !u.discard {
		u.content = append(u.content, c)
	}
	return true
}

// base64 undoes the encoding of RFC 2045 section 6.8. Characters that do
// not belong to it are skipped, the first "=" ends it, and an incomplete
// end gives the bytes it has. It reports whether all bytes had room.
func (u *unpacked) base64(encoded []byte) bool {
	var bits uint32
	count := 0
	for _, c := range encoded {
		switch {
		case c >= 'A' && c <= 'Z':
			c -= 'A'
		case c >= 'a' && c <= 'z':
			c -= 'a' - 26
		case c >= '0' && c <= '9':
			c += 52 - '0'
		case c == '+':
			c = 62
		case c == '/':
			c = 63
		case c == '=':
			return true
		default:
			continue
		}
		bits = bits<<6 | uint32(c)
		// Each character but the first of four completes a byte.
		if count++; count%4 == 1 {
			continue
		}
		if !u.add(byte(bits >> (6 - 2*((count-1)%4)))) {
			return false
		}
	}
	return true
}

// hexByte reads the two hexadecimal digits that s starts with.
func hexByte(s []byte) (byte, bool) {
	if len(s) < 2 {
		return 0, false
	}
	high, low := hexDigit(s[0]), hexDigit(s[1])
	return high<<4 | low, high < 16 && low < 16
}

// hexDigit gives the value of a hexadecimal digit, or 16.
func hexDigit(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return 16
}

// quotedPrintable undoes the encoding of RFC 2045 section 6.7. A "=" that
// starts no code stays. It reports whether all bytes had room.
func (u *unpacked) quotedPrintable(encoded []byte) bool {
	for len(encoded) > 0 {
		line, rest, ended := bytes.Cut(encoded, []byte("\n"))
		encoded = rest
		// Blanks at the end were added on the way, and are no content.
		line = bytes.TrimRight(line, " \t\r")
		line, soft := bytes.CutSuffix(line, []byte("="))
		for i := 0; i < len(line); i++ {
			c := line[i]
			if c == '=' {
				if decoded, ok := hexByte(line[i+1:]); ok {
					c = decoded
					i += 2
				}
			}
			if !u.add(c) {
				return false
			}
		}
		if ended && !soft && (!u.add('\r') || !u.add('\n')) {
			return false
		}
	}
	return true
}

// unpack undoes a transfer encoding; bytes in an unknown one stay as they
// are. It reports whether all bytes had room.
func (u *unpacked) unpack(encoded []byte, encoding string) bool {
	switch encoding {
	case "base64":
		return u.base64(encoded)
	case "quoted-printable":
		return u.quotedPrintable(encoded)
	}
	u.size = min(len(encoded), u.limit)
	if !u.discard {
		u.content = encoded[:u.size]
	}
	return u.size == len(encoded)
}

// isIdentity reports whether a transfer encoding leaves the bytes as they
// are.
func isIdentity(encoding string) bool {
	switch encoding {
	case "", "7bit", "8bit", "binary", "7-bit", "8-bit": // the last two are not registered
		return true
	}
	return false
}

// isKnownEncoding reports whether unpack can undo a transfer encoding.
func isKnownEncoding(encoding string) bool {
	return isIdentity(encoding) || encoding == "base64" || encoding == "quoted-printable"
}
