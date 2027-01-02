package article

import (
	"bytes"
	"crypto/rand"
	"errors"
	"maps"
	"net/mail"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/withdrawal"
)

// PostingTrace carries information observed by the reader service at injection.
type PostingTrace struct {
	ClientIP     netip.Addr
	ReverseNames []string
	ComplaintsTo string
}

func (trace PostingTrace) headers(identity string) (diagnostic, injectionInfo string) {
	diagnostic, injectionInfo = ".POSTED", identity
	if trace.ClientIP.IsValid() {
		ip := trace.ClientIP.String()
		pathHost, postingHost := ip, ip
		for _, name := range trace.ReverseNames {
			name = strings.ToLower(strings.TrimSuffix(name, "."))
			if validQualifiedHostname(name) {
				pathHost, postingHost = name, name+":"+ip
				break
			}
		}
		diagnostic += "." + pathHost
		injectionInfo += "; posting-host=" + strconv.Quote(postingHost)
	}
	if trace.ComplaintsTo != "" {
		injectionInfo += "; mail-complaints-to=" + strconv.Quote(trace.ComplaintsTo)
	}
	return diagnostic, injectionInfo
}

// Proto is a reader's post that may be injected: checked, and completed
// with Message-ID and Date, but without any trace of this site (RFC 5537
// section 3.5 steps 2 to 5). This is the article a moderator gets.
type Proto struct {
	Raw []byte
	// Parsed describes the article Inject makes of Raw. Until then, Path
	// is the poster's, or a lone tail entry if the poster gave none.
	Parsed Parsed
	// Target is the article a cancel or Supersedes withdraws, else empty.
	Target string
	// injectionDate is the Injection-Date that Inject adds, if any.
	injectionDate string
}

// CompletePost checks a reader's proto-article and completes it. It changes
// no field but a Message-ID with a private address as its domain, which it
// moves to the site's identity.
func CompletePost(raw []byte, identity string, now time.Time) (Proto, error) {
	headers, _, err := readHeaders(raw)
	if err != nil {
		return Proto{}, err
	}
	if len(headers.Values("Also-Control")) != 0 {
		return Proto{}, errors.New("unsupported reader Also-Control header")
	}
	if len(headers.Values("Injection-Info")) != 0 || len(headers.Values("Xref")) != 0 {
		return Proto{}, errors.New("post contains an existing injection trace")
	}
	if err := checkProtoPath(headers.Values("Path")); err != nil {
		return Proto{}, err
	}
	if len(headers.Values("Path")) == 0 {
		headers.Set("Path", pathTail)
	}

	var added [][2]string
	date := now.UTC().Format(time.RFC1123Z)
	hasID, hasDate := len(headers.Values("Message-ID")) != 0, len(headers.Values("Date")) != 0
	id, err := siteMessageID(headers.Values("Message-ID"), identity)
	if err != nil {
		return Proto{}, err
	}
	if id != "" {
		headers.Set("Message-ID", id)
		added = append(added, [2]string{"Message-ID", id})
	}
	if !hasDate {
		headers.Set("Date", date)
		added = append(added, [2]string{"Date", date})
	}

	parsed, err := parseHeaders(headers, articletext.ParseAddresses)
	if err != nil {
		return Proto{}, err
	}
	proto := Proto{Raw: raw, Parsed: parsed}
	// Posts that already include both fields may have been sent to other
	// injectors. Preserve any supplied Injection-Date and leave it absent
	// when both Date and Message-ID were supplied without it.
	if len(headers.Values("Injection-Date")) == 0 && (!hasDate || !hasID) {
		proto.injectionDate = date
		proto.Parsed.PostedAt = now.UTC().Truncate(time.Second)
	}
	composed, _ := mail.ParseDate(headers.Get("Date")) // parseHeaders has validated Date.
	latest := now.Add(24 * time.Hour)
	if proto.Parsed.PostedAt.After(latest) || composed.After(latest) {
		return Proto{}, errors.New("post date is too far in the future")
	}

	control := len(headers.Values("Control")) != 0
	supersede := len(headers.Values("Supersedes")) != 0
	if control && supersede {
		return Proto{}, errors.New("reader post cannot combine Control and Supersedes")
	}
	if control || supersede {
		proto.Target = strings.TrimSpace(headers.Get("Supersedes"))
		if control {
			proto.Target = withdrawal.CancelTarget(headers.Get("Control"))
		}
		if !ValidMessageID(proto.Target) || parsed.MessageID == proto.Target {
			return Proto{}, errors.New("expected a cancel or supersede targeting another Message-ID")
		}
	}

	if len(added) != 0 {
		proto.Raw = rewriteHeader(raw, func(name []byte) bool {
			return id != "" && bytes.EqualFold(name, []byte("Message-ID"))
		}, added)
	}
	return proto, nil
}

// InjectedPost carries the outgoing article and the private key for its owner
// record. Only Raw and Parsed describe the article sent to clients and peers.
type InjectedPost struct {
	Raw    []byte
	Parsed Parsed
	Key    [32]byte
}

// Inject makes the article to publish: it adds the site to Path, the trace
// of the injection and a Cancel-Lock, and for a withdrawal the site key of
// its Target.
func (p Proto) Inject(identity string, trace PostingTrace, accountID string, withdrawalKey [32]byte) (InjectedPost, error) {
	parsed, headers := p.Parsed, maps.Clone(p.Parsed.Headers)
	parsed.Headers = headers
	diagnostic, injectionInfo := trace.headers(identity)
	path := identity + "!" + diagnostic + "!" + headers.Get("Path")
	var err error
	if parsed.Path, err = parsePath(path); err != nil {
		return InjectedPost{}, err
	}
	added := [][2]string{{"Path", path}, {"Injection-Info", injectionInfo}}
	if p.injectionDate != "" {
		added = append(added, [2]string{"Injection-Date", p.injectionDate})
	}
	if p.Target != "" {
		keys := append(withdrawal.ValidKeys(headers.Values("Cancel-Key")), withdrawal.EncodeKey(withdrawalKey))
		added = append(added, [2]string{"Cancel-Key", strings.Join(keys, "\r\n ")})
	}
	siteLock, privateKey := withdrawal.NewPostLock(accountID, parsed.MessageID)
	locks := append(withdrawal.ValidLocks(headers.Values("Cancel-Lock")), siteLock)
	added = append(added, [2]string{"Cancel-Lock", strings.Join(locks, "\r\n ")})

	for _, field := range added {
		headers.Set(field[0], strings.ReplaceAll(field[1], "\r\n ", " "))
	}
	raw := rewriteHeader(p.Raw, func(name []byte) bool {
		return bytes.EqualFold(name, []byte("Path")) || bytes.EqualFold(name, []byte("Cancel-Lock")) ||
			p.Target != "" && bytes.EqualFold(name, []byte("Cancel-Key"))
	}, added)
	return InjectedPost{Raw: raw, Parsed: parsed, Key: privateKey}, nil
}

// rewriteHeader returns the article without the fields drop selects and
// with those in added at the end of its header. raw has passed readHeaders.
func rewriteHeader(raw []byte, drop func(name []byte) bool, added [][2]string) []byte {
	end := bytes.Index(raw, []byte("\r\n\r\n"))
	output := make([]byte, 0, len(raw)+512)
	skip := false
	for line := range bytes.SplitSeq(raw[:end], []byte("\r\n")) {
		if len(line) > 0 && line[0] != ' ' && line[0] != '\t' {
			name, _, _ := bytes.Cut(line, []byte(":"))
			skip = drop(name)
		}
		if !skip {
			output = append(output, line...)
			output = append(output, "\r\n"...)
		}
	}
	for _, field := range added {
		output = append(output, field[0]...)
		output = append(output, ": "...)
		output = append(output, field[1]...)
		output = append(output, "\r\n"...)
	}
	return append(output, raw[end+2:]...)
}

// siteMessageID returns the header value to write, or an empty value when the
// submitted header should be copied unchanged.
func siteMessageID(supplied []string, identity string) (string, error) {
	var left string
	switch len(supplied) {
	case 0:
		left = strings.ToLower(rand.Text())
	case 1:
		id := strings.TrimSpace(supplied[0])
		if !ValidMessageID(id) {
			return "", errors.New("invalid Message-ID header")
		}
		prefix, domain, _ := strings.Cut(id[1:len(id)-1], "@")
		addr, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(domain, "["), "]"))
		if err != nil || !addr.Is4() || !(addr.IsLoopback() || addr.IsPrivate()) {
			return "", nil
		}
		left = prefix
	default:
		return "", errors.New("expected one Message-ID header")
	}

	return SiteMessageID(left, identity)
}

// SiteMessageID returns the Message-ID with a left part and the site's path
// identity as its domain. It fails if the identity cannot stand there.
func SiteMessageID(left, identity string) (string, error) {
	if !validQualifiedHostname(identity) {
		return "", errors.New("set path-identity to a fully qualified site name to generate or replace a Message-ID")
	}
	id := "<" + left + "@" + identity + ">"
	if !ValidMessageID(id) {
		return "", errors.New("Message-ID exceeds 250 octets with the configured path-identity")
	}
	return id, nil
}

func validQualifiedHostname(name string) bool {
	lastDot := strings.LastIndexByte(name, '.')
	if lastDot < 0 || len(name) > 253 || strings.IndexFunc(name[lastDot+1:], asciiLetter) < 0 {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if len(label) == 0 || len(label) > 63 ||
			!asciiAlphanumeric(rune(label[0])) || !asciiAlphanumeric(rune(label[len(label)-1])) ||
			strings.IndexFunc(label, func(r rune) bool { return !asciiAlphanumeric(r) && r != '-' }) >= 0 {
			return false
		}
	}
	return true
}

// pathTail is the tail entry of a post without a Path.
const pathTail = "not-for-mail"

// checkProtoPath refuses a Path that an injecting agent has been at.
func checkProtoPath(values []string) error {
	if len(values) > 1 {
		return errors.New("expected at most one Path header")
	}
	for _, value := range values {
		for component := range strings.SplitSeq(value, "!") {
			component = strings.ToUpper(strings.TrimSpace(component))
			if component == ".POSTED" || strings.HasPrefix(component, ".POSTED.") {
				return errors.New("post contains an existing injection trace")
			}
		}
	}
	return nil
}
