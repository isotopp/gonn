// Package moderators holds the moderators list: which address a post to a
// moderated group goes to (RFC 6048 §2.4, INN's moderators file). It also
// writes the mail with the post (RFC 5537 §3.5.1).
package moderators

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/submission"
)

const (
	// File is the file in the nnrp directory that holds the list.
	File = "moderators"
	// MaxBytes bounds the list, as the file holds it.
	MaxBytes = 64 << 10

	what = "moderators list"
)

// Default is the list gonn init writes: the lines of INN's sample list, and
// the one that the moderation of de.* recommends for its groups.
// moderators.isc.org forwards posts to the public moderated groups; the
// lines above it are hierarchies it does not serve, or not quickly enough.
// Its last line also matches local groups, so their lines go above it.
const Default = `# Where posts to moderated groups go, one <patterns>:<address> per line.
# The first line that matches the group counts. %s is the group's name
# with dots changed to dashes.
#
# Put your local moderated groups first, such as
#   local.*:moderators@example.net
# or the last line sends their posts to moderators.isc.org.
#
# These lines come from INN's sample list, except the one for de.*, which
# its administration at dana.de recommends. moderators.isc.org forwards
# posts to the public moderated groups; the lines above it are hierarchies
# it does not serve well. Corrections for moderators.isc.org go to
# moderators-request@isc.org.
de.*:%s@moderators.dana.de
fido7.*:%s@fido7.org
fj.*:%s@moderators.fj-news.org
medlux.*:%s@news.medlux.ru
nl.*:%s@nl.news-admin.org
perl.*:news-moderator-%s@perl.org
relcom.*:%s@moderators.relcom.ru
si.*:%s@arnes.si
*:%s@moderators.isc.org
`

// List is a moderators list. The zero List is no list, which is not the
// same as an empty one.
type List struct {
	text  string
	lines []line
	set   bool
}

// line is one entry: the groups it is for and their address template.
type line struct {
	groups   groups.Policy
	template string
}

// Parse reads a list: one <patterns>:<address> per line, with gonn's group
// patterns, blank lines, and comment lines that start with "#". An error
// in a line is a sitefile.LineError.
func Parse(data []byte) (List, error) {
	text, err := sitefile.ParseText(what, MaxBytes, data)
	if err != nil {
		return List{}, err
	}
	list := List{text: text, set: true}
	for i, entry := range strings.Split(text, "\n") {
		entry = strings.Trim(entry, " \t")
		if entry == "" || entry[0] == '#' {
			continue
		}
		parsed, err := parseLine(entry)
		if err != nil {
			return List{}, &sitefile.LineError{Line: i + 1, Err: fmt.Errorf("line %d of the %s: %w", i+1, what, err)}
		}
		list.lines = append(list.lines, parsed)
	}
	return list, nil
}

// Load reads the list in the nnrp directory dir. Without the file there
// is none.
func Load(dir string) (List, error) {
	path := filepath.Join(dir, File)
	data, found, err := sitefile.ReadText(path, what, MaxBytes)
	if err != nil || !found {
		return List{}, err
	}
	list, err := Parse(data)
	if err != nil {
		return List{}, fmt.Errorf("%s: %w", path, err)
	}
	return list, nil
}

// IsSet reports whether there is a list, which may be empty.
func (l List) IsSet() bool { return l.set }

// Text is the list with its comments, as the file holds it.
func (l List) Text() string { return l.text }

// Published is the list as LIST MODERATORS gives it: RFC 6048 §2.4.2
// lines ended by LF, without comments.
func (l List) Published() string {
	var out strings.Builder
	for _, line := range l.lines {
		out.WriteString(line.groups.Wildmat() + ":" + line.template + "\n")
	}
	return out.String()
}

// Address returns the submission address of group, from the first line that
// matches it. It passes submission.CheckAddress; a group whose name makes
// it too long has none.
func (l List) Address(group string) (string, error) {
	if !groups.ValidName(group) {
		return "", fmt.Errorf("invalid group name %q", group)
	}
	for _, line := range l.lines {
		if line.groups.Match(group) {
			address := expand(line.template, group)
			if err := submission.CheckAddress(address); err != nil {
				return "", fmt.Errorf("the address for %s cannot be used: %w", group, err)
			}
			return address, nil
		}
	}
	return "", fmt.Errorf("no line of the moderators list matches %s", group)
}

func parseLine(entry string) (line, error) {
	patterns, template, found := strings.Cut(entry, ":")
	if !found {
		return line{}, errors.New("want <patterns>:<address>")
	}
	if strings.Trim(patterns, " \t") == "" {
		return line{}, errors.New("no group pattern before the colon")
	}
	policy, err := groups.Compile(patterns)
	if err != nil {
		return line{}, err
	}
	if policy.Wildmat() == "" {
		return line{}, fmt.Errorf("%q selects no group", patterns)
	}
	if err := checkTemplate(template); err != nil {
		return line{}, err
	}
	return line{groups: policy, template: template}, nil
}

// anyGroup has every kind of character a group name may have. A template
// that gives a valid address for it does so for every group whose name is
// not too long.
const anyGroup = "aA0.b+c-d_e"

func checkTemplate(template string) error {
	names := 0
	for i := 0; i < len(template); i++ {
		if template[i] != '%' {
			continue
		}
		i++
		switch {
		case i < len(template) && template[i] == 's':
			names++
		case i < len(template) && template[i] == '%':
		default:
			return fmt.Errorf("address %q: write %% as %%%%, and the group's name as %%s", template)
		}
	}
	if names > 1 {
		return fmt.Errorf("address %q has %%s more than once", template)
	}
	if submission.CheckAddress(expand(template, anyGroup)) != nil {
		return fmt.Errorf("%q is not a valid address: want a plain one such as news@example.net or %%s@example.net", template)
	}
	return nil
}

// expand replaces %s by the group's name with dots changed to dashes, and
// %% by a percent sign.
func expand(template, group string) string {
	return strings.NewReplacer("%%", "%", "%s", strings.ReplaceAll(group, ".", "-")).Replace(template)
}
