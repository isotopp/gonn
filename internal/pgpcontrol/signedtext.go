package pgpcontrol

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	// maxSignatureHeader bounds X-PGP-Sig. The one of a 4096-bit RSA key has
	// about 900 bytes.
	maxSignatureHeader = 8 << 10
	// maxSignedHeaders bounds the signed headers. Real messages have up to ten.
	maxSignedHeaders = 32
	// maxToken bounds the version and each name in X-PGP-Sig.
	maxToken = 100
	// armorLine is the length of a line of base64 in a signature.
	armorLine = 64
)

var (
	// errUnsigned is the error for an article without X-PGP-Sig.
	errUnsigned = errors.New("no X-PGP-Sig header")
	// errNotCovered is the error for a signature that may well be genuine,
	// but leaves out a header that gonn relies on.
	errNotCovered = errors.New("the signature leaves out a header")
)

// signature is what an X-PGP-Sig header says.
type signature struct {
	version string
	headers []string // the names of the signed headers, in their order
	armor   []byte   // the signature as an armored file
	packet  signaturePacket
}

// field is a header of an article: its value as pgpverify keeps it, with a
// line feed before each continuation line, and how often the header occurs.
type field struct {
	value string
	count int
	// plain is false for a header that pgpverify does not accept, or whose
	// value has a line of only blanks. Such a line becomes empty in the signed
	// text, so the header could take in the start of the body.
	plain bool
}

// signedMessage rebuilds the text that was signed from an article with CRLF
// line ends and without dot-stuffing, as INN's pgpverify does, and returns it
// with the signature. All errors but errUnsigned, errNotCovered and
// errOtherAlgorithm mean that the article is not as its signer made it.
func signedMessage(raw []byte) (sig signature, text []byte, err error) {
	sig, fields, body, err := readSigned(raw)
	if err != nil {
		return sig, nil, err
	}

	var message bytes.Buffer
	message.Grow(len(raw))
	fmt.Fprintf(&message, "X-Signed-Headers: %s\n", strings.Join(sig.headers, ","))
	for _, name := range sig.headers {
		// A signed header that the article does not have counts as empty.
		fmt.Fprintf(&message, "%s: %s\n", name, fields[strings.ToLower(name)].value)
	}
	message.WriteByte('\n')
	message.Write(bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n")))
	return sig, trimLines(message.Bytes()), nil
}

// readSigned reads the signature, the headers and the body of an article, and
// checks all that shows without the program.
func readSigned(raw []byte) (sig signature, fields map[string]field, body []byte, err error) {
	head, body, found := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !found {
		return sig, nil, nil, errors.New("no empty line after the headers")
	}
	fields = readFields(string(head))
	header := fields["x-pgp-sig"]
	switch {
	case header.count == 0:
		return sig, nil, nil, errUnsigned
	case bytes.Count(raw, []byte("\r")) != bytes.Count(raw, []byte("\r\n")) || bytes.Count(raw, []byte("\n")) != bytes.Count(raw, []byte("\r\n")):
		// NNTP refuses it too. The signed text does not show the difference, but
		// a checkgroups would have fewer lines, and so fewer groups.
		return sig, nil, nil, errors.New("a line does not end with CRLF")
	case header.count > 1:
		return sig, nil, nil, errors.New("more than one X-PGP-Sig header")
	}
	if sig, err = parseSignature(header.value); err != nil {
		return sig, nil, nil, err
	}
	return sig, fields, body, checkCovered(sig.headers, fields)
}

// Signs reports whether the signature of an article is for the header name
// too, as X-PGP-Sig says. It does not check the signature.
func Signs(article []byte, name string) bool {
	head, _, _ := bytes.Cut(article, []byte("\r\n\r\n"))
	parts := strings.Fields(readFields(string(head))["x-pgp-sig"].value)
	return len(parts) > 1 && slices.ContainsFunc(strings.Split(parts[1], ","), func(signed string) bool { return strings.EqualFold(signed, name) })
}

// readFields reads the headers of an article by their names in lower case.
// pgpverify minds the case, but a server on the way may have changed it, and
// the signature shows whether the value is the right one.
func readFields(head string) map[string]field {
	fields := map[string]field{}
	// The lines are joined at the end of a header. To add each to the value would
	// take seconds for a header of many short lines.
	name, current := "", field{}
	var lines []string
	keep := func() {
		current.value = strings.Join(lines, "\n")
		fields[name] = current
	}
	for line := range strings.SplitSeq(head, "\r\n") {
		if line != "" && (line[0] == ' ' || line[0] == '\t') {
			lines = append(lines, line)
			current.plain = current.plain && strings.Trim(line, " \t") != ""
			continue
		}
		keep()
		var value string
		name, value, _ = strings.Cut(line, ":")
		name = strings.ToLower(name)
		current = field{count: fields[name].count + 1}
		if len(value) > 1 && (value[0] == ' ' || value[0] == '\t') {
			value, current.plain = value[1:], true
		} else {
			value = ""
		}
		lines = append(lines[:0], value)
	}
	keep()
	return fields
}

// parseSignature reads the value of X-PGP-Sig: the version of the program that
// signed, the names of the signed headers with commas between them, and the
// signature in lines of base64, the last of which is its checksum. The value
// is from a stranger, and only what passes here gets into the armor and to the
// program.
func parseSignature(value string) (signature, error) {
	if len(value) > maxSignatureHeader {
		return signature{}, errors.New("the X-PGP-Sig header is too long")
	}
	parts := strings.Fields(value)
	if len(parts) < 4 {
		return signature{}, errors.New("the X-PGP-Sig header is incomplete")
	}
	sig := signature{version: parts[0], headers: strings.Split(parts[1], ",")}
	if !validToken(sig.version) {
		return signature{}, errors.New("the version in X-PGP-Sig is malformed")
	}
	if len(sig.headers) > maxSignedHeaders {
		return signature{}, errors.New("X-PGP-Sig names too many headers")
	}
	seen := map[string]bool{}
	for _, name := range sig.headers {
		if !validToken(name) || strings.Contains(name, ":") {
			return signature{}, errors.New("X-PGP-Sig has a malformed header name")
		}
		// Without repeats, the signed text is never much longer than the article.
		if seen[strings.ToLower(name)] {
			return signature{}, fmt.Errorf("X-PGP-Sig names the header %s twice", name)
		}
		seen[strings.ToLower(name)] = true
	}

	lines, checksum := parts[2:len(parts)-1], parts[len(parts)-1]
	for i, line := range lines {
		if len(line) > armorLine || i < len(lines)-1 && len(line) != armorLine {
			return signature{}, errors.New("the signature in X-PGP-Sig has a line of a wrong length")
		}
	}
	packet, err := base64.StdEncoding.DecodeString(strings.Join(lines, ""))
	if err != nil {
		return signature{}, errors.New("the signature in X-PGP-Sig is not base64")
	}
	sum, found := strings.CutPrefix(checksum, "=")
	decoded, err := base64.StdEncoding.DecodeString(sum)
	switch {
	case !found || err != nil || len(decoded) != 3:
		return signature{}, errors.New("the signature in X-PGP-Sig has no checksum")
	case !bytes.Equal(decoded, crc24(packet)):
		return signature{}, errors.New("the signature in X-PGP-Sig is damaged: the checksum is wrong")
	}
	if sig.packet, err = readSignaturePacket(packet); err != nil {
		return sig, err
	}
	sig.armor = fmt.Appendf(nil, "-----BEGIN PGP SIGNATURE-----\nVersion: %s\n\n%s\n%s\n-----END PGP SIGNATURE-----\n",
		sig.version, strings.Join(lines, "\n"), checksum)
	return sig, nil
}

// validToken reports whether s is short and has only printable ASCII.
func validToken(s string) bool {
	return s != "" && len(s) <= maxToken && !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' })
}

// checkCovered checks that no signed header occurs twice in the article, and
// that those which gonn relies on are there and signed. Without Control, a
// signature says nothing about the command. Without Message-ID and Date, an
// old message could come again as a new one: under another Message-ID it is
// not in the history, and with a new date it is not too old.
func checkCovered(signed []string, fields map[string]field) error {
	for _, name := range signed {
		f := fields[strings.ToLower(name)]
		if f.count > 1 {
			return fmt.Errorf("the signed header %s occurs more than once", name)
		}
		if f.count == 1 && !f.plain {
			return fmt.Errorf("the signed header %s is malformed", name)
		}
	}
	covered := func(name string) bool {
		return fields[strings.ToLower(name)].count == 1 &&
			slices.ContainsFunc(signed, func(s string) bool { return strings.EqualFold(s, name) })
	}
	if !covered("Control") {
		return errors.New("the signature does not cover Control")
	}
	for _, name := range []string{"Message-ID", "Date"} {
		if !covered(name) {
			return fmt.Errorf("%w: %s", errNotCovered, name)
		}
	}
	return nil
}

// trimLines removes the blanks before each line feed. Signers did so when
// signatures were still in the text, and pgpverify has kept it.
func trimLines(text []byte) []byte {
	trimmed := make([]byte, 0, len(text))
	for line := range bytes.Lines(text) {
		if content, ended := bytes.CutSuffix(line, []byte("\n")); ended {
			trimmed = append(append(trimmed, bytes.TrimRight(content, " \t")...), '\n')
		} else {
			trimmed = append(trimmed, line...)
		}
	}
	return trimmed
}
