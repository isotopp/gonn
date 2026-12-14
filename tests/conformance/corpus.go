//go:build conformance

package conformance

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// corpusDir holds the transit corpus: one article per .txt file.
const corpusDir = "testdata/transit"

// A corpus file starts with comment lines, "# key: value", that name the
// case (case), the RFC section it checks (rfc), and optionally the form of
// its Message-ID (id). The article follows. Files may have LF line ends;
// the article gets CRLF. Placeholders in {{...}} are filled in for each
// run and direction:
//
//	{{ID}}          the case's Message-ID, unique to the run and direction
//	{{ID name}}     the Message-ID that the case named name would get
//	{{TAG}}         the case name and direction, as in the Message-ID
//	{{RUN}}         the run id
//	{{SELF}}        the Path identity of the site the article is offered to
//	{{DATE z o}}    the time of the run in zone z (GMT, UT, EST or +hhmm;
//	                default +0000), moved by the Go duration o (default 0);
//	                both are optional
//	{{X*n}}         n times "x"
//	{{GROUPS n}}    local.one and n-1 groups local.fill-002, ... in a list
type corpusCase struct {
	Name     string // the file name without .txt
	Case     string // what the case tests
	RFC      string // the RFC section it comes from
	idForm   string // the Message-ID form, with {{TAG}} and {{RUN}}
	template []byte // the article, with CRLF line ends
}

const defaultIDForm = "<{{TAG}}.{{RUN}}@conformance.test>"

// loadCorpus reads every .txt file of fsys, in name order.
func loadCorpus(fsys fs.FS) ([]corpusCase, error) {
	names, err := fs.Glob(fsys, "*.txt")
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, errors.New("the corpus has no .txt files")
	}
	slices.Sort(names)
	cases := make([]corpusCase, 0, len(names))
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		c, err := parseCorpusFile(name, data)
		if err != nil {
			return nil, err
		}
		cases = append(cases, c)
	}
	return cases, nil
}

// parseCorpusFile reads one corpus file: the header comment, then the
// article, whose line ends become CRLF.
func parseCorpusFile(name string, data []byte) (corpusCase, error) {
	fail := func(format string, args ...any) (corpusCase, error) {
		return corpusCase{}, fmt.Errorf("corpus file %s: %s", name, fmt.Sprintf(format, args...))
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if strings.Contains(text, "\r") {
		return fail("bare CR; the article needs CRLF or LF line ends")
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		return fail("no line end after the last line")
	}
	c := corpusCase{Name: strings.TrimSuffix(path.Base(name), ".txt"), idForm: defaultIDForm}
	lines := strings.SplitAfter(text, "\n")
	for len(lines) > 0 && strings.HasPrefix(lines[0], "#") {
		comment := strings.TrimSpace(strings.TrimPrefix(lines[0], "#"))
		lines = lines[1:]
		key, value, found := strings.Cut(comment, ":")
		value = strings.TrimSpace(value)
		switch {
		case !found || value == "":
			return fail("comment %q is not \"key: value\"", comment)
		case key == "case":
			c.Case = value
		case key == "rfc":
			c.RFC = value
		case key == "id":
			c.idForm = value
		default:
			return fail("unknown comment key %q", key)
		}
	}
	article := strings.Join(lines, "")
	switch {
	case c.Case == "":
		return fail("no \"# case:\" comment")
	case c.RFC == "":
		return fail("no \"# rfc:\" comment")
	case strings.TrimSpace(article) == "":
		return fail("no article after the comment")
	}
	c.template = []byte(strings.ReplaceAll(article, "\n", "\r\n"))
	return c, nil
}

// renderContext is what a case's placeholders are filled from.
type renderContext struct {
	Direction string // the direction tag, part of each Message-ID
	Self      string // the Path identity of the site the article goes to
	Now       time.Time
}

var placeholder = regexp.MustCompile(`\{\{[^{}]*\}\}`)

// render fills in the case's placeholders and returns its Message-ID and
// article.
func (c corpusCase) render(rc renderContext) (string, []byte, error) {
	id, err := fillPlaceholders(c.idForm, c.Name, rc, "")
	if err != nil {
		return "", nil, fmt.Errorf("corpus case %s, id: %w", c.Name, err)
	}
	article, err := fillPlaceholders(string(c.template), c.Name, rc, id)
	if err != nil {
		return "", nil, fmt.Errorf("corpus case %s: %w", c.Name, err)
	}
	return id, []byte(article), nil
}

func fillPlaceholders(text, name string, rc renderContext, id string) (string, error) {
	var problems []string
	filled := placeholder.ReplaceAllStringFunc(text, func(match string) string {
		value, err := placeholderValue(strings.Fields(match[2:len(match)-2]), name, rc, id)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", match, err))
		}
		return value
	})
	if strings.Contains(filled, "{{") || strings.Contains(filled, "}}") {
		problems = append(problems, "unbalanced {{ or }}")
	}
	if len(problems) > 0 {
		return "", errors.New(strings.Join(problems, "; "))
	}
	return filled, nil
}

func placeholderValue(words []string, name string, rc renderContext, id string) (string, error) {
	if len(words) == 0 {
		return "", errors.New("empty placeholder")
	}
	tag := func(name string) string { return name + "-" + rc.Direction }
	switch head, args := words[0], words[1:]; {
	case head == "ID" && len(args) == 0 && id != "":
		return id, nil
	case head == "ID" && len(args) == 1:
		return messageID(tag(args[0])), nil
	case head == "TAG" && len(args) == 0:
		return tag(name), nil
	case head == "RUN" && len(args) == 0:
		return runID, nil
	case head == "SELF" && len(args) == 0:
		return rc.Self, nil
	case head == "DATE":
		return corpusDate(rc.Now, args)
	case strings.HasPrefix(head, "X*") && len(args) == 0:
		n, err := strconv.Atoi(head[2:])
		if err != nil || n <= 0 {
			return "", errors.New("X*n needs a positive count")
		}
		return strings.Repeat("x", n), nil
	case head == "GROUPS" && len(args) == 1:
		n, err := strconv.Atoi(args[0])
		if err != nil || n <= 0 {
			return "", errors.New("GROUPS needs a positive count")
		}
		groups := []string{"local.one"}
		for i := 2; i <= n; i++ {
			groups = append(groups, fmt.Sprintf("local.fill-%03d", i))
		}
		return strings.Join(groups, ","), nil
	}
	return "", errors.New("unknown placeholder")
}

// corpusDate formats now in the zone of args (RFC 5536 section 3.1.1 and
// RFC 5322 sections 3.3 and 4.3), moved by the duration in args.
func corpusDate(now time.Time, args []string) (string, error) {
	zone, offset := "+0000", time.Duration(0)
	zoneSet, offsetSet := false, false
	for _, arg := range args {
		if d, err := time.ParseDuration(arg); err == nil && strings.HasSuffix(arg, "h") && !offsetSet {
			offset, offsetSet = d, true
		} else if !zoneSet && !offsetSet {
			zone, zoneSet = arg, true
		} else {
			return "", fmt.Errorf("unexpected %q", arg)
		}
	}
	at := now.Add(offset)
	const layout = "Mon, 02 Jan 2006 15:04:05"
	switch zone {
	case "GMT", "UT":
		return at.UTC().Format(layout) + " " + zone, nil
	case "EST":
		return at.In(time.FixedZone("EST", -5*3600)).Format(layout) + " EST", nil
	}
	if len(zone) == 5 && (zone[0] == '+' || zone[0] == '-') {
		hours, errH := strconv.Atoi(zone[1:3])
		minutes, errM := strconv.Atoi(zone[3:])
		if errH == nil && errM == nil && minutes < 60 {
			seconds := (hours*60 + minutes) * 60
			if zone[0] == '-' {
				seconds = -seconds
			}
			return at.In(time.FixedZone(zone, seconds)).Format(layout + " -0700"), nil
		}
	}
	return "", fmt.Errorf("unknown zone %q", zone)
}

// withReplacement returns a copy of the case named name, with old replaced
// by new in its article exactly once.
func (c corpusCase) withReplacement(name, old, new string) (corpusCase, error) {
	if n := bytes.Count(c.template, []byte(old)); n != 1 {
		return corpusCase{}, fmt.Errorf("corpus case %s holds %q %d times, want once", c.Name, old, n)
	}
	changed := c
	changed.Name = name
	changed.template = bytes.Replace(c.template, []byte(old), []byte(new), 1)
	return changed, nil
}
