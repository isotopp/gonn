// Package article parses unframed Netnews articles without rewriting the bytes.
package article

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net/mail"
	"net/netip"
	"net/textproto"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/groups"
)

// Parsed contains the full headers, group set and Path identities used by
// admission and routing.
type Parsed struct {
	Headers    textproto.MIMEHeader
	MessageID  string
	Newsgroups []string
	// Path holds the Path identities that show which agents have seen the
	// article, leftmost first: not the tail entry, not the diagnostics,
	// and none after a POSTED diagnostic (RFC 5537 sections 3.2 and 3.6).
	Path     []string
	PostedAt time.Time
}

// PathNames reports whether any of identities is one of the article's
// Path identities, compared without case. The Path identities are those
// in Path, so the tail entry and those after a POSTED diagnostic do not
// count (RFC 5537 section 3.6).
func (p Parsed) PathNames(identities []string) bool {
	for _, entry := range p.Path {
		for _, identity := range identities {
			if strings.EqualFold(entry, identity) {
				return true
			}
		}
	}
	return false
}

// Approved reports whether the article has an Approved header with a
// mailbox list (RFC 5536 section 3.2.1). As in From, names may be in raw bytes.
func (p Parsed) Approved() bool {
	return ValidMailboxList(strings.ToValidUTF8(p.Headers.Get("Approved"), "?"))
}

// Parse verifies the mandatory Netnews fields and extracts their values. Names
// in From may be in raw bytes of a legacy character set, which RFC 5536 section
// 2.2 does not allow, but old newsreaders write; a post may not (CompletePost).
// Its error is a *ParseError.
func Parse(raw []byte) (Parsed, error) {
	headers, _, err := readHeaders(raw)
	if err != nil {
		return Parsed{}, parseError(raw, err)
	}
	parsed, err := parseHeaders(headers, articletext.ParseRawAddresses)
	if err != nil {
		return Parsed{}, parseError(raw, err)
	}
	return parsed, nil
}

func readHeaders(raw []byte) (textproto.MIMEHeader, int, error) {
	end := bytes.Index(raw, []byte("\r\n\r\n"))
	if end < 0 {
		return nil, 0, errors.New("missing header and body separator")
	}
	// textproto also ends a line at a bare LF, which would let one wire line
	// carry a second field. NNTP framing refuses bare CR and LF already; the
	// parser refuses them too so that it does not rely on its caller.
	block := raw[:end+2]
	lineEnds := bytes.Count(block, []byte("\r\n"))
	if bytes.Count(block, []byte("\r")) != lineEnds || bytes.Count(block, []byte("\n")) != lineEnds {
		return nil, 0, errors.New("malformed article headers")
	}
	reader := textproto.NewReader(bufio.NewReader(bytes.NewReader(raw[:end+4])))
	headers, err := reader.ReadMIMEHeader()
	if err != nil {
		return nil, 0, errors.New("malformed article headers")
	}
	// textproto keeps spaces in names. A blank before the colon is RFC 5322
	// obsolete syntax (section 4.5.8), which RFC 5536 does not allow in an
	// article, and other servers may read "Path : x" as Path. Blanks inside a
	// name are not valid in any syntax.
	for name := range headers {
		if strings.ContainsAny(name, " \t") {
			return nil, 0, errors.New("malformed article header name")
		}
	}
	return headers, end, nil
}

// parseHeaders reads From with parseFrom.
func parseHeaders(headers textproto.MIMEHeader, parseFrom func(string) ([]*mail.Address, error)) (Parsed, error) {
	for _, field := range []string{"Date", "From", "Message-Id", "Newsgroups", "Path", "Subject"} {
		if len(headers.Values(field)) != 1 {
			return Parsed{}, fmt.Errorf("expected one %s header", field)
		}
	}
	for _, field := range []string{"Approved", "Archive", "Control", "Distribution", "Expires", "Followup-To",
		"Injection-Date", "Injection-Info", "Lines", "Organization", "Summary", "Supersedes", "User-Agent", "Xref"} {
		if len(headers.Values(field)) > 1 {
			return Parsed{}, fmt.Errorf("duplicate %s header", field)
		}
	}
	id := strings.TrimSpace(headers.Get("Message-Id"))
	if !ValidMessageID(id) {
		return Parsed{}, errors.New("invalid Message-ID header")
	}
	if _, err := parseFrom(headers.Get("From")); err != nil {
		return Parsed{}, errors.New("invalid From header")
	}
	postedAt, err := mail.ParseDate(headers.Get("Date"))
	if err != nil {
		return Parsed{}, errors.New("invalid Date header")
	}
	if len(headers.Values("Injection-Date")) != 0 {
		postedAt, err = mail.ParseDate(headers.Get("Injection-Date"))
		if err != nil {
			return Parsed{}, errors.New("invalid Injection-Date header")
		}
	}
	groups, err := parseNewsgroups(headers.Get("Newsgroups"))
	if err != nil {
		return Parsed{}, err
	}
	path, err := parsePath(headers.Get("Path"))
	if err != nil {
		return Parsed{}, err
	}
	return Parsed{Headers: headers, MessageID: id, Newsgroups: groups, Path: path, PostedAt: postedAt}, nil
}

// ValidMailboxList reports whether value is a mailbox-list, the content of
// Approved (RFC 5536 section 3.2.1). It takes out the comments first, since
// net/mail refuses one in front of an address. That function
// also takes RFC 5322 groups ("name: a@b, c@d;"), which a mailbox-list does
// not have: in a valid address list, a semicolon outside quoted strings and
// domain literals ends a group.
func ValidMailboxList(value string) bool {
	plain := make([]byte, 0, len(value))
	quoted, comments, literal := false, 0, false
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c == '\\' && i+1 < len(value):
			if comments == 0 {
				plain = append(plain, c, value[i+1])
			}
			i++
			continue
		case quoted:
			quoted = c != '"'
		case literal:
			literal = c != ']'
		case c == '(':
			comments++
			continue
		case c == ')' && comments > 0:
			if comments--; comments == 0 {
				plain = append(plain, ' ')
			}
			continue
		case comments > 0:
			continue
		case c == '"':
			quoted = true
		case c == '[':
			literal = true
		case c == ';':
			return false
		}
		plain = append(plain, c)
	}
	_, err := articletext.ParseAddresses(string(plain))
	return comments == 0 && err == nil
}

func parseNewsgroups(value string) ([]string, error) {
	var names []string
	seen := make(map[string]bool)
	for group := range strings.SplitSeq(value, ",") {
		name := strings.TrimSpace(group)
		if !groups.ValidName(name) {
			return nil, errors.New("invalid Newsgroups header")
		}
		if !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	return names, nil
}

func parsePath(value string) ([]string, error) {
	parts := strings.Split(value, "!")
	tail := strings.TrimSpace(parts[len(parts)-1])
	if !validPathComponent(tail) {
		return nil, errors.New("invalid Path tail")
	}
	parts = parts[:len(parts)-1]
	var identities []string
	posted := false
	for i := 0; i < len(parts); i++ {
		identity := strings.TrimSpace(parts[i])
		if !ValidPathIdentity(identity) {
			return nil, errors.New("invalid Path identity")
		}
		if !posted {
			identities = append(identities, identity)
		}
		if i+1 < len(parts) {
			if diagnostic := strings.TrimSpace(parts[i+1]); isPathDiagnostic(diagnostic) {
				posted = posted || isPostedDiagnostic(diagnostic)
				i++
			}
		}
	}
	return identities, nil
}

// isPostedDiagnostic reports whether a Path diagnostic is the POSTED one
// an injecting agent adds, alone or with the source's name or address
// (RFC 5537 section 3.2.1, step 2).
func isPostedDiagnostic(diagnostic string) bool {
	keyword, _, _ := strings.Cut(strings.TrimPrefix(diagnostic, "."), ".")
	return strings.HasPrefix(diagnostic, ".") && keyword == "POSTED"
}

// ValidPathIdentity reports whether an identity can be used in the Path trace.
func ValidPathIdentity(identity string) bool {
	for component := range strings.SplitSeq(identity, ".") {
		if !validPathComponent(component) {
			return false
		}
	}
	return true
}

func validPathComponent(name string) bool {
	return name != "" && strings.IndexFunc(name, func(r rune) bool {
		return !asciiAlphanumeric(r) && r != '-' && r != '_'
	}) < 0
}

func isPathDiagnostic(value string) bool {
	if value == "" {
		return true // The second exclamation point in a matched identity.
	}
	keyword, identity, hasIdentity := strings.Cut(strings.TrimPrefix(value, "."), ".")
	if value[0] == '.' && keyword != "" && strings.IndexFunc(keyword, func(r rune) bool {
		return !asciiLetter(r)
	}) < 0 {
		if !hasIdentity {
			return true
		}
		if _, err := netip.ParseAddr(identity); err == nil {
			return true
		}
		for component := range strings.SplitSeq(identity, ".") {
			if !validPathComponent(component) {
				return false
			}
		}
		return true
	}
	addr, err := netip.ParseAddr(value)
	return err == nil && addr.Is4()
}

// ValidMessageID reports whether id conforms to the RFC 5536 syntax.
func ValidMessageID(id string) bool {
	if len(id) < 5 || len(id) > 250 || id[0] != '<' || id[len(id)-1] != '>' {
		return false
	}
	left, right, found := strings.Cut(id[1:len(id)-1], "@")
	if !found || !validDotAtom(left) {
		return false
	}
	if len(right) >= 2 && right[0] == '[' && right[len(right)-1] == ']' {
		return strings.IndexFunc(right[1:len(right)-1], func(r rune) bool {
			return r < 33 || r > 126 || strings.ContainsRune(">[]\\", r)
		}) < 0
	}
	return validDotAtom(right)
}

func validDotAtom(value string) bool {
	for atom := range strings.SplitSeq(value, ".") {
		if atom == "" || strings.IndexFunc(atom, func(r rune) bool {
			return !asciiAlphanumeric(r) && !strings.ContainsRune("!#$%&'*+-/=?^_`{|}~", r)
		}) >= 0 {
			return false
		}
	}
	return true
}

func asciiAlphanumeric(r rune) bool {
	return asciiLetter(r) || r >= '0' && r <= '9'
}

func asciiLetter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}
