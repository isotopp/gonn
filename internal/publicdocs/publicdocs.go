// Package publicdocs looks for things in documentation that must not be
// public. Every gonn site serves docs/ to everybody, without a login, so a
// test runs it over that directory.
//
// It finds, line by line and in every file:
//
//   - the first line of a private key in PEM form;
//   - a complete Argon2 verifier. One that is cut short, as in
//     "$argon2id$v=19$m=65536,t=3,p=1$...", passes;
//   - an IP address that is not reserved for documentation (RFC 5737, RFC
//     3849), private, loopback or unspecified;
//   - a mail address or host name whose domain is not reserved (RFC 2606:
//     .example, .test, .invalid, .localhost, and example.com, .net and .org).
//
// Settings, files and newsgroups look like host names: site.yaml,
// storage.reload, comp.lang.go. So what counts as a host name depends on where
// it is:
//
//   - The host of a URL and the domain of a mail address count if they have a
//     dot, whatever their last part is. A Message-ID counts as a mail address.
//   - Any other dotted word counts only if its last part is in topLevel. File
//     extensions at its end are taken off first, so that a file named after a
//     host is found.
//
// It cannot see everything. It misses a host name without a dot, one outside
// a URL whose last part is not in topLevel, one with more text joined to its
// end, anything broken over two lines or encoded, and a private address that is
// really in use. It knows no passwords, tokens or names of people. Reading a
// change remains necessary.
package publicdocs

import (
	"fmt"
	"io/fs"
	"net/netip"
	"regexp"
	"strings"
)

// Kind says what a finding is.
type Kind string

const (
	PrivateKey  Kind = "private key"
	Verifier    Kind = "password verifier"
	MailAddress Kind = "mail address"
	HostName    Kind = "host name"
	IPAddress   Kind = "IP address"
)

// Finding is one thing that must not be public, with the place it is at.
type Finding struct {
	File string
	Line int
	Kind Kind
	// Text is the address or name. It is empty for a key or a verifier, so
	// that a report does not spread the secret further.
	Text string
}

func (f Finding) String() string {
	return strings.TrimSpace(fmt.Sprintf("%s:%d: %s %s", f.File, f.Line, f.Kind, f.Text))
}

// topLevel has the last parts that make a dotted word a host name: the common
// generic domains and countries, and two that private networks use. Those that
// are also file extensions, newsgroups or English words, such as md, sh, pl and to, are
// left out: outside a URL they are hardly ever a domain here.
var topLevel = set(`com net org edu gov mil int info biz io dev app cloud online
	site arpa lan internal
	at au be br ca ch cn cz de dk ee es eu fi fr gr hu ie il it jp kr lt lu lv
	mx nl no nz pt ro ru se si sk tr tv ua uk us za
	ai bg by cc cy eco farm fm fyi gg gl hk hr id in is li me mt network nu one
	online page rs sg social space su systems tech tw xyz zone`)

// fileExtensions are taken off the end of a dotted word.
var fileExtensions = set(`cer cfg conf crt csr gz key log pem sqlite tar txt yaml yml`)

var (
	privateKey = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY`)
	verifier   = regexp.MustCompile(`\$argon2(?:id|i|d)\$(?:v=\d+\$)?[a-z0-9=,]+\$[A-Za-z0-9+/]+=*\$[A-Za-z0-9+/]+`)

	urlHost = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://(?:[^\s/@]*@)?([A-Za-z0-9.-]+)`)
	// %40 is the @ of a Message-ID in a path.
	mailAddress = regexp.MustCompile(`[A-Za-z0-9._%+~-]+(?:@|%40)([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+)`)
	// Whole words with two colons; those that are no address do not parse.
	ipv6       = regexp.MustCompile(`[0-9A-Za-z.]*:[0-9A-Za-z.]*:[0-9A-Za-z.:]*`)
	dottedWord = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9-]*(?:\.[A-Za-z0-9-]+)+`)
)

var documentation = []netip.Prefix{
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// Scan reads every file of fsys and returns what must not be public, in the
// order of the files and lines. The keys of exceptions are host names, mail
// addresses and IP addresses that may be there, in lower case, and the values
// say why. An exception holds for exactly that text: one for a host name does
// not allow mail addresses at that host, or names below it.
func Scan(fsys fs.FS, exceptions map[string]string) ([]Finding, error) {
	var findings []Finding
	err := fs.WalkDir(fsys, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(data), "\n") {
			for _, f := range scanLine(line) {
				if _, ok := exceptions[strings.ToLower(f.Text)]; ok {
					continue
				}
				f.File, f.Line = path, i+1
				findings = append(findings, f)
			}
		}
		return nil
	})
	return findings, err
}

// scanLine looks for one kind after the other. Each takes what it recognised
// out of the line, so that a mail address is not also a host name.
func scanLine(line string) []Finding {
	var findings []Finding
	add := func(kind Kind, text string) {
		findings = append(findings, Finding{Kind: kind, Text: text})
	}
	if privateKey.MatchString(line) {
		add(PrivateKey, "")
	}
	if verifier.MatchString(line) {
		add(Verifier, "")
	}
	line = take(line, urlHost, func(_, host string) bool {
		if _, err := netip.ParseAddr(host); err == nil {
			return false // left for the IP addresses below
		}
		if strings.Contains(host, ".") && !reserved(host) {
			add(HostName, host)
		}
		return true
	})
	line = take(line, mailAddress, func(address, domain string) bool {
		if !reserved(domain) {
			add(MailAddress, address)
		}
		return true
	})
	line = take(line, ipv6, func(text, _ string) bool {
		text = strings.TrimRight(text, ".") // the end of a sentence
		if !strings.HasSuffix(text, "::") {
			text = strings.TrimSuffix(text, ":")
		}
		address, err := netip.ParseAddr(text)
		if err == nil && !harmless(address) {
			add(IPAddress, text)
		}
		return err == nil
	})
	take(line, dottedWord, func(word, _ string) bool {
		if address, err := netip.ParseAddr(word); err == nil {
			if !harmless(address) {
				add(IPAddress, word)
			}
			return true
		}
		name, last := word, ""
		for {
			dot := strings.LastIndexByte(name, '.')
			if dot < 0 {
				return true
			}
			last = strings.ToLower(name[dot+1:])
			if !fileExtensions[last] {
				break
			}
			name = name[:dot]
		}
		if topLevel[last] && !reserved(name) {
			add(HostName, name)
		}
		return true
	})
	return findings
}

// take calls use with each match of re in line and its first group, and
// returns the line with the matches blanked for which use returns true.
func take(line string, re *regexp.Regexp, use func(match, group string) bool) string {
	rest := []byte(line)
	for _, m := range re.FindAllStringSubmatchIndex(line, -1) {
		group := ""
		if len(m) > 2 {
			group = line[m[2]:m[3]]
		}
		if use(line[m[0]:m[1]], group) {
			copy(rest[m[0]:m[1]], strings.Repeat(" ", m[1]-m[0]))
		}
	}
	return string(rest)
}

// reserved reports whether nobody can own the host name (RFC 2606).
func reserved(host string) bool {
	labels := strings.Split(strings.ToLower(strings.TrimSuffix(host, ".")), ".")
	last := labels[len(labels)-1]
	switch last {
	case "example", "test", "invalid", "localhost":
		return true
	case "com", "net", "org":
		return len(labels) > 1 && labels[len(labels)-2] == "example"
	}
	return false
}

// harmless reports whether the address belongs to nobody in particular.
func harmless(address netip.Addr) bool {
	address = address.Unmap()
	if address.IsLoopback() || address.IsPrivate() || address.IsUnspecified() {
		return true
	}
	for _, prefix := range documentation {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

func set(words string) map[string]bool {
	result := map[string]bool{}
	for _, word := range strings.Fields(words) {
		result[word] = true
	}
	return result
}
