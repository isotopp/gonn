package articletext

import (
	"iter"
	"strings"
)

// Lines returns the parts of an article as one text, line by line: quotations with their
// marks, signatures below "-- ", and an article inside with its header. Each line has its
// line feed, but the last one may lack it. attachment returns the lines that stand for an
// attachment; without it, attachments are left out.
//
// A quotation deeper than MaxQuoteLevel has that many marks.
//
// The text can be several times as long as the article, since each line of a quotation
// gets its marks. So the lines are made one after the other, and a caller with a limit
// stops there. Nothing is made visible: see Visible.
func Lines(parts []Part, attachment func(Part) iter.Seq[string]) iter.Seq[string] {
	return func(yield func(string) bool) {
		joined := joiner{yield: yield, attachment: attachment}
		if joined.parts(parts) && joined.open != "" {
			yield(joined.open)
		}
	}
}

// joiner joins texts to lines. Each part begins on a new line.
type joiner struct {
	yield      func(string) bool
	attachment func(Part) iter.Seq[string]
	open       string // The last line, if it has no line feed yet.
}

// parts and those below return false if the caller wants no more.
func (j *joiner) parts(parts []Part) bool {
	for _, part := range parts {
		if !j.part(part) {
			return false
		}
	}
	return true
}

func (j *joiner) part(part Part) bool {
	if j.open != "" {
		line := j.open + "\n"
		if j.open = ""; !j.yield(line) {
			return false
		}
	}
	switch part.Kind {
	case KindQuote:
		marks := strings.Repeat(">", min(part.Level, MaxQuoteLevel)) + " "
		if part.Level == maxLevel {
			return j.lines(marks, withoutMarks(part.Text))
		}
		return j.lines(marks, strings.Lines(part.Text))
	case KindSignature:
		return j.line("-- \n") && j.lines("", strings.Lines(part.Text))
	case KindAttachment:
		return j.attachment == nil || j.lines("", j.attachment(part))
	case KindArticle:
		for _, header := range part.Headers {
			if !j.line(header.Name + ": " + header.Value + "\n") {
				return false
			}
		}
		return j.line("\n") && j.parts(part.Parts)
	default:
		return j.lines("", strings.Lines(part.Text))
	}
}

// withoutMarks gives the lines of a text without the marks that Decode left at their
// start, since it counts no more than maxLevel of them.
func withoutMarks(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for line := range strings.Lines(text) {
			if strings.HasPrefix(line, ">") {
				line = strings.TrimLeft(line, "> ")
			}
			if !yield(line) {
				return
			}
		}
	}
}

func (j *joiner) lines(marks string, lines iter.Seq[string]) bool {
	for line := range lines {
		if !j.line(marks + line) {
			return false
		}
	}
	return true
}

// line passes a line on. Only the last one of a part may lack its line feed.
func (j *joiner) line(line string) bool {
	if !strings.HasSuffix(line, "\n") {
		j.open = line
		return true
	}
	return j.yield(line)
}
