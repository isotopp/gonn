package article

import (
	"bytes"
	"crypto/rand"
	"errors"
	"net/mail"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"gonn/internal/withdrawal"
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

// InjectedPost carries the outgoing article and the private key for its owner
// record. Only Raw and Parsed describe the article sent to clients and peers.
type InjectedPost struct {
	Raw    []byte
	Parsed Parsed
	Key    [32]byte
}

// InjectPost completes a reader proto-article. It calls authorizeWithdrawal
// to obtain the site key for a valid cancel or supersede request.
func InjectPost(raw []byte, identity string, now time.Time, trace PostingTrace, accountID string, authorizeWithdrawal func(string) ([32]byte, error)) (InjectedPost, error) {
	headers, end, err := readHeaders(raw)
	if err != nil {
		return InjectedPost{}, err
	}
	// The obsolete blank before the colon is tolerated only in transit. A
	// new post must use the current syntax, which the rewrite below expects.
	for line := range bytes.SplitSeq(raw[:end], []byte("\r\n")) {
		if name, _, _ := bytes.Cut(line, []byte(":")); len(line) > 0 && line[0] != ' ' && line[0] != '\t' &&
			bytes.ContainsAny(name, " \t") {
			return InjectedPost{}, errors.New("malformed article header name")
		}
	}
	if len(headers.Values("Also-Control")) != 0 {
		return InjectedPost{}, errors.New("unsupported reader Also-Control header")
	}
	if len(headers.Values("Injection-Info")) != 0 || len(headers.Values("Xref")) != 0 {
		return InjectedPost{}, errors.New("post contains an existing injection trace")
	}

	diagnostic, injectionInfo := trace.headers(identity)
	path, err := injectionPath(headers.Values("Path"), identity+"!"+diagnostic+"!")
	if err != nil {
		return InjectedPost{}, err
	}
	headers.Set("Path", path)
	headers.Set("Injection-Info", injectionInfo)
	added := [][2]string{{"Path", path}, {"Injection-Info", injectionInfo}}
	date := now.UTC().Format(time.RFC1123Z)
	hasID, hasDate := len(headers.Values("Message-ID")) != 0, len(headers.Values("Date")) != 0
	id, err := siteMessageID(headers.Values("Message-ID"), identity)
	if err != nil {
		return InjectedPost{}, err
	}
	if id != "" {
		headers.Set("Message-ID", id)
		added = append(added, [2]string{"Message-ID", id})
	}
	if !hasDate {
		headers.Set("Date", date)
		added = append(added, [2]string{"Date", date})
	}
	// Posts that already include both fields may have been sent to other
	// injectors. Preserve any supplied Injection-Date and leave it absent
	// when both Date and Message-ID were supplied without it.
	if len(headers.Values("Injection-Date")) == 0 && (!hasDate || !hasID) {
		headers.Set("Injection-Date", date)
		added = append(added, [2]string{"Injection-Date", date})
	}

	parsed, err := parseHeaders(headers)
	if err != nil {
		return InjectedPost{}, err
	}
	composed, _ := mail.ParseDate(headers.Get("Date")) // parseHeaders has validated Date.
	latest := now.Add(24 * time.Hour)
	if parsed.PostedAt.After(latest) || composed.After(latest) {
		return InjectedPost{}, errors.New("post date is too far in the future")
	}

	control := len(headers.Values("Control")) != 0
	supersede := len(headers.Values("Supersedes")) != 0
	if control && supersede {
		return InjectedPost{}, errors.New("reader post cannot combine Control and Supersedes")
	}
	if control || supersede {
		target := strings.TrimSpace(headers.Get("Supersedes"))
		if control {
			target = withdrawal.CancelTarget(headers.Get("Control"))
		}
		if !ValidMessageID(target) || authorizeWithdrawal == nil || parsed.MessageID == target {
			return InjectedPost{}, errors.New("expected a cancel or supersede targeting another Message-ID")
		}
		key, err := authorizeWithdrawal(target)
		if err != nil {
			return InjectedPost{}, err
		}
		keys := append(withdrawal.ValidKeys(headers.Values("Cancel-Key")), withdrawal.EncodeKey(key))
		headers.Set("Cancel-Key", strings.Join(keys, " "))
		added = append(added, [2]string{"Cancel-Key", strings.Join(keys, "\r\n ")})
	}

	siteLock, privateKey := withdrawal.NewPostLock(accountID, parsed.MessageID)
	locks := append(withdrawal.ValidLocks(headers.Values("Cancel-Lock")), siteLock)
	headers.Set("Cancel-Lock", strings.Join(locks, " "))
	added = append(added, [2]string{"Cancel-Lock", strings.Join(locks, "\r\n ")})

	output := make([]byte, 0, len(raw)+256)
	skip := false
	for line := range bytes.SplitSeq(raw[:end], []byte("\r\n")) {
		if len(line) > 0 && line[0] != ' ' && line[0] != '\t' {
			name, _, _ := bytes.Cut(line, []byte(":"))
			skip = bytes.EqualFold(name, []byte("Path")) || bytes.EqualFold(name, []byte("Cancel-Lock")) ||
				id != "" && bytes.EqualFold(name, []byte("Message-ID")) ||
				(control || supersede) && bytes.EqualFold(name, []byte("Cancel-Key"))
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
	return InjectedPost{Raw: append(output, raw[end+2:]...), Parsed: parsed, Key: privateKey}, nil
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

func injectionPath(values []string, prefix string) (string, error) {
	if len(values) == 0 {
		return prefix + "not-for-mail", nil
	}
	if len(values) != 1 {
		return "", errors.New("expected at most one Path header")
	}
	for component := range strings.SplitSeq(values[0], "!") {
		component = strings.ToUpper(strings.TrimSpace(component))
		if component == ".POSTED" || strings.HasPrefix(component, ".POSTED.") {
			return "", errors.New("post contains an existing injection trace")
		}
	}
	if _, err := parsePath(values[0]); err != nil {
		return "", err
	}
	return prefix + values[0], nil
}
