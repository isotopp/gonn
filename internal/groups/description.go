package groups

import (
	"fmt"
	"strings"
)

// MaxDescriptionBytes is the longest group description, in bytes.
const MaxDescriptionBytes = 512

// moderatedFlag marks a moderated group after its description in LIST
// NEWSGROUPS and in newgroup and checkgroups bodies (RFC 5537 §4.2).
const moderatedFlag = " (Moderated)"

// CheckDescription checks a group description: RFC 5537 §4.2
// eightbit-utext words, that is visible characters and bytes from 127 to
// 255, separated by spaces or TABs, at most MaxDescriptionBytes long, and
// without "(Moderated)", which only the moderation state adds on output.
// The empty description, no description, is valid. Bytes beyond ASCII
// need not be UTF-8: they are passed on unchanged (RFC 3977 §7.6.6).
func CheckDescription(text string) error {
	if len(text) > MaxDescriptionBytes {
		return fmt.Errorf("the description is %d bytes, more than %d", len(text), MaxDescriptionBytes)
	}
	for i := range len(text) {
		switch b := text[i]; {
		case b == ' ' || b == '\t':
			if i == 0 || i == len(text)-1 {
				return fmt.Errorf("the description starts or ends with a blank")
			}
		case b < '!':
			return fmt.Errorf("the description contains the control character %q", b)
		}
	}
	if strings.Contains(text, strings.TrimPrefix(moderatedFlag, " ")) {
		return fmt.Errorf("the description contains %q, which gonn adds for a moderated group",
			strings.TrimPrefix(moderatedFlag, " "))
	}
	return nil
}

// NewsgroupsDescription is the description LIST NEWSGROUPS shows for the
// group: its description, with " (Moderated)" added for a moderated group
// (RFC 5537 §4.2). It is empty for a group without a description.
func (g Group) NewsgroupsDescription() string {
	if g.Description == "" || !g.Moderated {
		return g.Description
	}
	return g.Description + moderatedFlag
}

// check checks the group's name and description.
func (g Group) check() error {
	if !ValidName(g.Name) {
		return fmt.Errorf("invalid newsgroup name %q", g.Name)
	}
	if err := CheckDescription(g.Description); err != nil {
		return fmt.Errorf("group %q: %w", g.Name, err)
	}
	return nil
}
