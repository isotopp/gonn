package submission

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DefaultPort is the port of a server given without one (RFC 6409).
const DefaultPort = "587"

// The limits of RFC 5321 section 4.5.3.1 on an address.
const (
	maxLocalPart = 64
	maxAddress   = 254
)

// CheckAddress reports why address cannot be an envelope address. It takes
// a plain ASCII local@domain without quotes, comments or a display name,
// with a host name as the domain, so nothing in it can end the command it
// goes into.
func CheckAddress(address string) error {
	local, domain, found := strings.Cut(address, "@")
	if !found || len(address) > maxAddress || len(local) > maxLocalPart || !validLocalPart(local) || !validHostName(domain) {
		if len(address) > maxAddress {
			address = address[:maxAddress] + "..."
		}
		return fmt.Errorf("%+q is not a plain mail address such as news@example.net", address)
	}
	return nil
}

// validLocalPart reports whether local is a dot-atom (RFC 5322 section
// 3.2.3).
func validLocalPart(local string) bool {
	for atom := range strings.SplitSeq(local, ".") {
		if atom == "" || strings.ContainsFunc(atom, func(r rune) bool {
			return !letterOrDigit(r) && !strings.ContainsRune("!#$%&'*+-/=?^_`{|}~", r)
		}) {
			return false
		}
	}
	return true
}

func validHostName(name string) bool {
	for label := range strings.SplitSeq(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' ||
			strings.ContainsFunc(label, func(r rune) bool { return !letterOrDigit(r) && r != '-' }) {
			return false
		}
	}
	return true
}

func letterOrDigit(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

// ServerAddress returns the host:port to connect to for text, a host name
// or IP address with or without a port.
func ServerAddress(text string) (string, error) {
	host, port, err := net.SplitHostPort(text)
	if err != nil {
		host, port = strings.TrimSuffix(strings.TrimPrefix(text, "["), "]"), DefaultPort
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 || !validHostName(host) && net.ParseIP(host) == nil {
		return "", fmt.Errorf("%q is not a mail server such as mail.example.net or mail.example.net:587", text)
	}
	return net.JoinHostPort(host, port), nil
}

// checkText refuses a message that would not arrive as it is: net/smtp
// turns a bare LF into CRLF and ends the last line if it is open, and
// servers differ on a bare CR (RFC 5321 section 2.3.8) and NUL.
func checkText(text []byte) error {
	lines := bytes.Count(text, []byte("\r\n"))
	switch {
	case !bytes.HasSuffix(text, []byte("\r\n")):
		return errors.New("the message does not end with a line end")
	case bytes.Count(text, []byte("\r")) != lines || bytes.Count(text, []byte("\n")) != lines:
		return errors.New("the message has a CR or LF that is not part of a line end")
	case bytes.IndexByte(text, 0) >= 0:
		return errors.New("the message has a NUL byte")
	}
	return nil
}

// headerOf returns the header of a message, all of it if it has no body.
func headerOf(text []byte) []byte {
	header, _, _ := bytes.Cut(text, []byte("\r\n\r\n"))
	return header
}

func eightBit(text []byte) bool {
	return bytes.ContainsFunc(text, func(r rune) bool { return r >= utf8.RuneSelf })
}
