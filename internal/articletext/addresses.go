package articletext

import (
	"bytes"
	"io"
	"mime"
	"net/mail"
	"strings"
)

// addressParser also reads names in other character sets than the three that
// net/mail knows, which refuses the whole list for them.
var addressParser = mail.AddressParser{WordDecoder: &mime.WordDecoder{CharsetReader: func(charset string, content io.Reader) (io.Reader, error) {
	encoded, err := io.ReadAll(io.LimitReader(content, maxText))
	if err != nil {
		return nil, err
	}
	name, _, _ := strings.Cut(charset, "*") // A language may follow (RFC 2231 section 5).
	text, _ := new(decoder).decodeCharset(encoded, name)
	return bytes.NewReader(bytes.ToValidUTF8(text, []byte("\uFFFD"))), nil
}}}

// ParseAddresses reads a list of addresses, such as that in From. Encoded names
// may be in any character set; one that is not known is read as Decode reads a
// text without one. Raw text must be UTF-8.
func ParseAddresses(value string) ([]*mail.Address, error) {
	return addressParser.ParseList(value)
}

// ParseRawAddresses is ParseAddresses for a value that may have names in raw
// bytes of a legacy character set. Each run of them becomes a question mark.
func ParseRawAddresses(value string) ([]*mail.Address, error) {
	return ParseAddresses(strings.ToValidUTF8(value, "?"))
}
