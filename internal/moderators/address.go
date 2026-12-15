package moderators

import "strings"

// validAddress reports whether address is an addr-spec (RFC 5322 §3.4.1)
// in ASCII. It takes no comments and no blanks, which the RFC allows in
// some places, and none of its obsolete forms. net/mail is more lenient:
// it also takes display names, comments and UTF-8.
func validAddress(address string) bool {
	if strings.HasPrefix(address, `"`) {
		end := quotedEnd(address)
		return end > 0 && strings.HasPrefix(address[end:], "@") && validDomain(address[end+1:])
	}
	local, domain, found := strings.Cut(address, "@")
	return found && dotAtom(local) && validDomain(domain)
}

// quotedEnd returns the length of the quoted string that text starts
// with, or 0 if it does not end or has a character it may not have.
func quotedEnd(text string) int {
	for i := 1; i < len(text); i++ {
		if text[i] == '"' {
			return i + 1
		}
		if text[i] == '\\' {
			i++
		}
		if i == len(text) || !visible(text[i]) {
			return 0
		}
	}
	return 0
}

func validDomain(domain string) bool {
	literal, found := strings.CutPrefix(domain, "[")
	if !found {
		return dotAtom(domain)
	}
	literal, found = strings.CutSuffix(literal, "]")
	for i := range len(literal) {
		if !visible(literal[i]) || strings.IndexByte(`[]\`, literal[i]) >= 0 {
			return false
		}
	}
	return found && literal != ""
}

// dotAtom reports whether text is a dot-atom (RFC 5322 §3.2.3).
func dotAtom(text string) bool {
	for atom := range strings.SplitSeq(text, ".") {
		if atom == "" {
			return false
		}
		for i := range len(atom) {
			if !visible(atom[i]) || strings.IndexByte(`()<>[]:;@\,."`, atom[i]) >= 0 {
				return false
			}
		}
	}
	return true
}

// visible reports whether c is a visible ASCII character.
func visible(c byte) bool { return c > ' ' && c < 0x7f }
