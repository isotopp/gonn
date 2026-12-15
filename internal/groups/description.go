package groups

import (
	"fmt"
	"strings"
)

// MaxDescriptionBytes is the longest group description, in bytes.
const MaxDescriptionBytes = 512

// moderatedFlag marks a moderated group after its description in LIST
// NEWSGROUPS and in newgroup and checkgroups bodies (RFC 5537 §4.2).
const moderatedFlag = "(Moderated)"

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
	if strings.Contains(text, moderatedFlag) {
		return fmt.Errorf("the description contains %q, which gonn adds for a moderated group", moderatedFlag)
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
	return g.Description + " " + moderatedFlag
}

// checked checks the group's name, description and submission form, and
// returns the group as a catalogue stores it, without the default form.
func (g Group) checked() (Group, error) {
	if !ValidName(g.Name) {
		return Group{}, fmt.Errorf("invalid newsgroup name %q", g.Name)
	}
	if err := CheckDescription(g.Description); err != nil {
		return Group{}, fmt.Errorf("group %q: %w", g.Name, err)
	}
	if g.Submission == "" {
		return g, nil
	}
	if _, err := ParseSubmission(string(g.Submission)); err != nil {
		return Group{}, fmt.Errorf("group %q: %w", g.Name, err)
	}
	if !g.Moderated {
		return Group{}, fmt.Errorf("group %q is not moderated, so it has no submission form", g.Name)
	}
	if g.Submission == SubmissionWrapped {
		g.Submission = ""
	}
	return g, nil
}

// ParseNewsgroupsLine reads a newsgroups line (RFC 5537 §4.2
// newsgroups-line), as in a newgroup's application/news-groupinfo and a
// checkgroups body: a group name, blanks, the description, and
// " (Moderated)" at its end for a moderated group. The RFC asks for TABs
// after the name; spaces are taken too, as older software sent them. The
// flag must follow a blank or stand alone. A trailing CR and the blanks
// around the description are dropped. Neither the name nor the
// description is checked.
func ParseNewsgroupsLine(line string) (name, description string, moderated bool) {
	line = strings.TrimSuffix(line, "\r")
	name, rest, _ := strings.Cut(line, "\t")
	if i := strings.IndexByte(name, ' '); i >= 0 {
		name, rest = line[:i], line[i:]
	}
	rest = strings.Trim(rest, " \t")
	if before, found := strings.CutSuffix(rest, moderatedFlag); found &&
		(before == "" || strings.HasSuffix(before, " ") || strings.HasSuffix(before, "\t")) {
		return name, strings.TrimRight(before, " \t"), true
	}
	return name, rest, false
}
