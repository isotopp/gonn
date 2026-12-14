//go:build conformance

package conformance

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The reader comparison runs the same commands at both sites and compares
// the replies after normalising what is site data: article numbers, Xref,
// the head of Path, article sizes, the text after a reply code, the order
// of LIST output, CAPABILITIES' IMPLEMENTATION line, DATE's value, HELP's
// text, and LIST ACTIVE.TIMES' times and creators. Everything else is
// compared line by line.

// siteIdentities are the Path identities of the two sites (inn-setup.md).
var siteIdentities = []string{"server.home.koehntopp.de", "gonn-conformance.test"}

// dateTolerance is how far a site's DATE may be from the harness's clock.
const dateTolerance = 10 * time.Minute

// maxDetail bounds the detail of a comparison row.
const maxDetail = 600

// exchange is one command and its replies at one site.
type exchange struct {
	command string    // the command line sent
	status  Response  // the first reply
	data    []string  // the lines of a multi-line reply, nil for none
	final   *Response // POST: the reply to the article, kept on the first line
	err     error     // the session failed; there is no reply
}

// sharedGroup holds the shared articles of the reader comparison.
const sharedGroup = "local.test"

// numbering maps one site's article numbers of the shared articles in
// sharedGroup to the labels both sites use for them.
type numbering map[int64]string

// in returns the numbering for article numbers of group: the labels apply
// only in sharedGroup.
func (n numbering) in(group string) numbering {
	if group == sharedGroup {
		return n
	}
	return nil
}

// number normalises an article number: a shared article's number becomes
// its label, 0 stays, any other number becomes N. Anything that is not a
// number is returned as it is.
func (n numbering) number(field string) string {
	value, err := strconv.ParseInt(field, 10, 64)
	switch {
	case err != nil || value < 0:
		return field
	case value == 0:
		return "0"
	case n[value] != "":
		return n[value]
	default:
		return "N"
	}
}

// count normalises an article count: 0 stays, any other becomes N.
func count(field string) string {
	if value, err := strconv.ParseInt(field, 10, 64); err == nil && value > 0 {
		return "N"
	}
	return field
}

// normaliseGreeting keeps the greeting's code.
func normaliseGreeting(greeting Response) string {
	return strconv.Itoa(greeting.Code)
}

// verb returns the command's name and, for LIST, its keyword.
func verb(command string) (name, keyword string) {
	fields := strings.Fields(strings.ToUpper(command))
	if len(fields) == 0 {
		return "", ""
	}
	if fields[0] == "LIST" {
		if len(fields) == 1 {
			return "LIST", "ACTIVE"
		}
		return "LIST", fields[1]
	}
	if len(fields) > 1 {
		return fields[0], fields[1]
	}
	return fields[0], ""
}

// multiLine says whether the reply with this code to the command has a data
// block (RFC 3977 section 3.4.1 and each command's section).
func multiLine(command string, code int) bool {
	switch code {
	case 100, 101, 215, 220, 221, 222, 224, 225, 230, 231, 282:
		return true
	case 211:
		name, _ := verb(command)
		return name == "LISTGROUP"
	}
	return false
}

// normalise returns the exchange as the lines that are compared.
func normalise(ex exchange, numbers numbering, now time.Time) []string {
	if ex.err != nil {
		return []string{"no reply: " + ex.err.Error()}
	}
	name, keyword := verb(ex.command)
	lines := []string{normaliseStatus(name, ex.status, numbers, now)}
	if ex.data != nil {
		lines = append(lines, normaliseData(name, keyword, ex.data, numbers)...)
	}
	if ex.final != nil {
		lines[0] += " " + strconv.Itoa(ex.final.Code)
	}
	return lines
}

// normaliseStatus keeps a status line's code and the arguments RFC 3977
// gives it, with article numbers normalised, and drops the free text.
func normaliseStatus(name string, status Response, numbers numbering, now time.Time) string {
	code := strconv.Itoa(status.Code)
	fields := strings.Fields(status.Text)
	switch {
	case status.Code == 111:
		return code + " " + normaliseDate(status.Text, now)
	case status.Code == 211 && len(fields) >= 4:
		group := numbers.in(fields[3])
		return strings.Join([]string{code, count(fields[0]), group.number(fields[1]), group.number(fields[2]), fields[3]}, " ")
	case status.Code >= 220 && status.Code <= 223 && len(fields) >= 2 && slices.Contains([]string{"ARTICLE", "HEAD", "BODY", "STAT", "NEXT", "LAST"}, name):
		return code + " " + numbers.number(fields[0]) + " " + fields[1]
	}
	return code
}

// normaliseDate turns a valid DATE value close to the harness's clock into
// a placeholder (RFC 3977 section 7.1).
func normaliseDate(text string, now time.Time) string {
	value, _, _ := strings.Cut(strings.TrimSpace(text), " ")
	at, err := time.Parse("20060102150405", value)
	if err != nil || len(value) != 14 {
		return value + " (not yyyymmddhhmmss)"
	}
	if d := at.Sub(now); d > dateTolerance || d < -dateTolerance {
		return value + " (not within 10 minutes)"
	}
	return "yyyymmddhhmmss"
}

func normaliseData(name, keyword string, data []string, numbers numbering) []string {
	switch name {
	case "CAPABILITIES":
		return normaliseCapabilities(data)
	case "HELP":
		return normaliseHelp(data)
	case "LIST":
		return normaliseList(keyword, data, numbers)
	case "NEWGROUPS":
		return sorted(mapLines(data, func(line string) string { return activeLine(line, numbers) }))
	case "LISTGROUP":
		return mapLines(data, numbers.number)
	case "OVER", "XOVER":
		return mapLines(data, func(line string) string { return overviewLine(line, numbers) })
	case "HDR", "XHDR":
		return mapLines(data, func(line string) string { return headerLine(keyword, line, numbers) })
	case "ARTICLE", "HEAD":
		return normaliseArticle(data)
	}
	return data
}

func mapLines(data []string, f func(string) string) []string {
	out := make([]string, len(data))
	for i, line := range data {
		out[i] = f(line)
	}
	return out
}

func sorted(lines []string) []string {
	slices.Sort(lines)
	return lines
}

// normaliseCapabilities drops IMPLEMENTATION, sorts each line's arguments
// and the lines, and keeps VERSION first (RFC 3977 section 5.2.2).
func normaliseCapabilities(data []string) []string {
	var version, rest []string
	for _, line := range data {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		label := strings.ToUpper(fields[0])
		switch label {
		case "IMPLEMENTATION":
			continue
		case "VERSION":
			version = append(version, line)
			continue
		}
		args := fields[1:]
		slices.Sort(args)
		rest = append(rest, strings.Join(append([]string{label}, args...), " "))
	}
	return append(version, sorted(rest)...)
}

// normaliseHelp keeps the sorted set of command names that HELP lists:
// the first word of each line, if it is in capitals (RFC 3977 section 7.2
// leaves the text free).
func normaliseHelp(data []string) []string {
	var names []string
	for _, line := range data {
		fields := strings.Fields(line)
		if len(fields) == 0 || !isCommandName(fields[0]) || slices.Contains(names, fields[0]) {
			continue
		}
		names = append(names, fields[0])
	}
	return sorted(names)
}

func isCommandName(word string) bool {
	if len(word) < 3 {
		return false
	}
	for _, c := range word {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}

// normaliseList sorts the LIST output (RFC 3977 section 7.6 gives no
// order), except OVERVIEW.FMT, whose order is the overview's.
func normaliseList(keyword string, data []string, numbers numbering) []string {
	switch keyword {
	case "OVERVIEW.FMT":
		return data
	case "ACTIVE":
		return sorted(mapLines(data, func(line string) string { return activeLine(line, numbers) }))
	case "ACTIVE.TIMES":
		return sorted(mapLines(data, activeTimesLine))
	case "COUNTS":
		return sorted(mapLines(data, func(line string) string { return countsLine(line, numbers) }))
	}
	return sorted(slices.Clone(data))
}

// activeLine normalises "group high low status" (RFC 3977 section 7.6.3).
func activeLine(line string, numbers numbering) string {
	f := strings.Fields(line)
	if len(f) != 4 {
		return line
	}
	group := numbers.in(f[0])
	return strings.Join([]string{f[0], group.number(f[1]), group.number(f[2]), f[3]}, " ")
}

// countsLine normalises "group high low count status" (RFC 6048 section 2.2).
func countsLine(line string, numbers numbering) string {
	f := strings.Fields(line)
	if len(f) != 5 {
		return line
	}
	group := numbers.in(f[0])
	return strings.Join([]string{f[0], group.number(f[1]), group.number(f[2]), count(f[3]), f[4]}, " ")
}

// activeTimesLine keeps the form of "group time creator" (RFC 3977 section
// 7.6.4): the time and the creator are each site's own.
func activeTimesLine(line string) string {
	f := strings.Fields(line)
	if len(f) != 3 {
		return line
	}
	if _, err := strconv.ParseInt(f[1], 10, 64); err != nil {
		return line
	}
	return f[0] + " TIME CREATOR"
}

// overviewLine normalises an overview line (RFC 3977 section 8.3): the
// article number, the size, and an Xref field.
func overviewLine(line string, numbers numbering) string {
	fields := strings.Split(line, "\t")
	var out []string
	for i, field := range fields {
		switch {
		case i == 0:
			field = numbers.number(field)
		case i == 6:
			field = sizeValue(field)
		case i > 7 && hasHeaderName(field, "Xref"):
			continue
		}
		out = append(out, field)
	}
	return strings.Join(out, "\t")
}

// headerLine normalises "number value" of HDR and XHDR (RFC 3977 section
// 8.5, RFC 2980 section 2.6) for the header the command names.
func headerLine(header, line string, numbers numbering) string {
	number, value, found := strings.Cut(line, " ")
	if !found {
		return numbers.number(line)
	}
	switch strings.ToUpper(header) {
	case "PATH":
		value = normalisePath(value)
	case "XREF":
		value = "XREF"
	case ":BYTES":
		value = sizeValue(value)
	}
	return numbers.number(number) + " " + value
}

// sizeValue normalises an article size: it changes with Path and Xref.
func sizeValue(field string) string {
	if _, err := strconv.ParseInt(field, 10, 64); err == nil {
		return "N"
	}
	return field
}

func hasHeaderName(line, name string) bool {
	return len(line) > len(name) && line[len(name)] == ':' && strings.EqualFold(line[:len(name)], name)
}

// normaliseArticle drops Xref and normalises Path in the header section
// of an article or HEAD reply. Folded headers are unfolded first; the
// body is left as it is.
func normaliseArticle(data []string) []string {
	var out []string
	inHeader := true
	for i := 0; i < len(data); i++ {
		line := data[i]
		if !inHeader || line == "" {
			inHeader = false
			out = append(out, line)
			continue
		}
		for i+1 < len(data) && data[i+1] != "" && (data[i+1][0] == ' ' || data[i+1][0] == '\t') {
			i++
			line += data[i]
		}
		switch {
		case hasHeaderName(line, "Xref"):
			continue
		case hasHeaderName(line, "Path"):
			line = "Path: " + normalisePath(line[len("Path:"):])
		}
		out = append(out, line)
	}
	return out
}

// normalisePath drops the leading site identities and diagnostics of a
// Path (RFC 5537 section 3.2.1), so both sites show the part the article
// brought with it. White space around the "!" is folding and goes too.
func normalisePath(value string) string {
	elements := strings.Split(strings.Join(strings.Fields(value), ""), "!")
	for len(elements) > 1 {
		head := elements[0]
		if head != "" && !strings.HasPrefix(head, ".") && !slices.Contains(siteIdentities, strings.ToLower(head)) {
			break
		}
		elements = elements[1:]
	}
	return strings.Join(elements, "!")
}

// diffLines returns the lines only INN has, with "-", and those only gonn
// has, with "+", in the order of a longest common subsequence.
func diffLines(inn, gonn []string) []string {
	// lcs[i][j] is the length of the longest common subsequence of
	// inn[i:] and gonn[j:].
	lcs := make([][]int, len(inn)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(gonn)+1)
	}
	for i := len(inn) - 1; i >= 0; i-- {
		for j := len(gonn) - 1; j >= 0; j-- {
			if inn[i] == gonn[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(inn) || j < len(gonn) {
		switch {
		case i < len(inn) && j < len(gonn) && inn[i] == gonn[j]:
			i, j = i+1, j+1
		case i < len(inn) && (j == len(gonn) || lcs[i+1][j] >= lcs[i][j+1]):
			out = append(out, "-"+inn[i])
			i++
		default:
			out = append(out, "+"+gonn[j])
			j++
		}
	}
	return out
}

// compareDetail describes the comparison of one exchange for the report.
func compareDetail(inn, gonn []string) string {
	if slices.Equal(inn, gonn) {
		if len(inn) == 1 {
			return inn[0]
		}
		return summary(inn)
	}
	if len(inn) == 1 && len(gonn) == 1 {
		return fmt.Sprintf("INN %s, gonn %s", inn[0], gonn[0])
	}
	detail := fmt.Sprintf("INN %s; gonn %s; -INN +gonn: %s", summary(inn), summary(gonn), strings.Join(diffLines(inn, gonn), "; "))
	if len(detail) > maxDetail {
		detail = detail[:maxDetail] + "..."
	}
	return detail
}

// summary is the first line of a transcript and the number of lines after it.
func summary(lines []string) string {
	if len(lines) == 0 {
		return "nothing"
	}
	n := len(lines) - 1
	if n == 1 {
		return lines[0] + ", 1 line"
	}
	return fmt.Sprintf("%s, %d lines", lines[0], n)
}
