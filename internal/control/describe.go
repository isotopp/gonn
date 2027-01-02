package control

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/pgpcontrol"
)

const (
	// MaxThings is how many of the things that a request is about its
	// description names.
	MaxThings = 20
	// MaxText is the size in bytes to which each text of a description is cut,
	// and all its things together.
	MaxText = 1 << 10
)

type thingsKey struct{}

// CollectThings returns a context for running an action, and the place where the
// things are that the action names with NameThings.
func CollectThings(ctx context.Context) (context.Context, *[]string) {
	things := new([]string)
	return context.WithValue(ctx, thingsKey{}, things), things
}

// NameThings says what the action that runs with ctx is about, for its entry in the
// journal, if the arguments do not say it. The first ones matter most, since only
// MaxThings are kept. Only the goroutine of the action calls it.
func NameThings(ctx context.Context, names []string) {
	if things, ok := ctx.Value(thingsKey{}).(*[]string); ok {
		*things = append(*things, names...)
	}
}

// HiddenError stands for an error that quotes a secret.
const HiddenError = "it failed; the error is left out, since it quotes a password"

// Description is what the journal and the log may show of a request. It has no
// secret and no long input.
type Description struct {
	// About has the first things that the request is about, and Count the number
	// of all.
	About []string
	Count int
	// Details has the other arguments, as name=value, or the text of an action with
	// Result.
	Details string
	// Error is why the request failed, and empty if it did not.
	Error string
}

// Describe describes a request that changes something, and that failed with the
// error failure, or did not if that is empty. named are the things that the action
// named itself (NameThings). They come after those in the arguments. isSetting says
// whether gonn has a setting of a name.
func Describe(req Request, failure string, isSetting func(name string) bool, named ...string) Description {
	req = described(req)
	action := actions[req.Action]
	d := description{isSetting: isSetting}
	args, options, fits := action.match(req.Args)
	if !fits {
		// Nobody knows which argument is what, so one that should have been
		// elsewhere can be a password.
		d.detail("arguments", fmt.Sprintf("%d that do not fit", len(req.Args)))
		if slices.ContainsFunc(action.Args, func(arg Arg) bool { return arg.Kind == Secret }) {
			d.secrets = req.Args
		}
	} else {
		for i, arg := range args {
			d.add(arg, req.Args[i], req.Args)
		}
		for i := 0; i < len(options); i += 2 {
			d.detail(options[i], options[i+1])
		}
	}
	for _, name := range named {
		d.thing(name)
	}
	if d.quotesSecret(failure) {
		failure = HiddenError
	}
	return Description{About: d.about, Count: d.count, Details: cut(strings.Join(d.details, " "), MaxText), Error: cut(failure, MaxText)}
}

// described returns the request that the description of req is about: the one that it
// carries, if it does.
func described(req Request) Request {
	if actions[req.Action].Carries {
		_, inner := Carried(req.Args)
		if carried, found := actions[inner.Action]; found && !carried.Carries {
			return inner
		}
	}
	return req
}

// WithResult returns d with the output of the action, if the journal gets that.
func (d Description) WithResult(action, output string) Description {
	if !actions[action].Result {
		return d
	}
	if text := strings.Join(slices.Collect(strings.FieldsFuncSeq(output, func(r rune) bool { return r == '\n' })), "; "); text != "" {
		d.Details = cut(strings.TrimSpace(d.Details+" "+text), MaxText)
	}
	return d
}

// Carried returns the request in the arguments of an action that Carries, and what was
// agreed to, which stands before it. agreed is empty if the request comes first, as from
// the command of v0.8.0.
func Carried(args []string) (agreed string, request Request) {
	if len(args) > 0 {
		if _, found := actions[args[0]]; !found {
			agreed, args = args[0], args[1:]
		}
	}
	if len(args) == 0 {
		return agreed, Request{}
	}
	return agreed, Request{Action: args[0], Args: args[1:]}
}

// match says which argument each value is. The values of options follow, as
// pairs. fits is false if the action does not take these values.
func (a Action) match(values []string) (args []Arg, options []string, fits bool) {
	args = slices.Clone(a.Args)
	for i := len(args) - 1; i >= 0 && len(args) > len(values); i-- {
		if args[i].Optional {
			args = slices.Delete(args, i, i+1)
		}
	}
	if len(args) > len(values) {
		return nil, nil, false
	}
	for a.Repeats && len(args) < len(values) {
		args = append(args, a.Args[len(a.Args)-1])
	}
	options = values[len(args):]
	if len(options)%2 != 0 {
		return nil, nil, false
	}
	for i := 0; i < len(options); i += 2 {
		if !slices.Contains(a.Options, options[i]) {
			return nil, nil, false
		}
	}
	return args, options, true
}

// Fits reports whether the action takes these arguments, as far as their number
// and the names of options tell.
func (a Action) Fits(args []string) bool {
	_, _, fits := a.match(args)
	return fits
}

// description is a Description that is being made.
type description struct {
	isSetting func(name string) bool
	about     []string
	aboutSize int
	count     int
	details   []string
	secrets   []string
}

// hasLogin reports whether an address has a login, as in user:password@host.
func hasLogin(address string) bool {
	login, _, found := strings.Cut(address, "@")
	return found && strings.Contains(login, ":")
}

func (d *description) add(arg Arg, value string, all []string) {
	switch arg.Kind {
	case Shown:
		d.detail(arg.Name, value)
	case ShownIfSet:
		if value != "" {
			d.detail(arg.Name, value)
		}
	case Setting:
		// The value for a mistyped name can be a secret too, and an address can have
		// a password in it.
		if !d.isSetting(all[0]) || SoundsSecret(all[0]) || hasLogin(value) {
			d.secrets = append(d.secrets, value)
			return
		}
		d.detail(arg.Name, value)
	case Thing:
		d.thing(value)
	case FlaggedThing:
		name, flag, flagged := strings.Cut(value, " ")
		d.thing(name)
		if flagged && d.count <= MaxThings {
			d.detail(name, flag)
		}
	case NamedValue:
		name, value, _ := strings.Cut(value, "=")
		d.detail(name, value)
	case Lines:
		d.lines(arg.Name, value)
	case KeyFile:
		if data, err := base64.StdEncoding.DecodeString(value); err == nil {
			if key, err := pgpcontrol.ParseKeyFile(data); err == nil {
				d.thing(key.Fingerprint)
			}
		}
	case Size:
		d.detail(arg.Name, fmt.Sprintf("%d bytes", len(value)))
	case Unshown:
	default: // Secret, and a kind that somebody forgot here.
		d.secrets = append(d.secrets, value)
	}
}

// thing adds a thing that the request is about.
func (d *description) thing(name string) {
	d.count++
	name = cut(name, MaxText)
	d.aboutSize += len(name) // Also of one that does not fit, so none after it does.
	if len(d.about) < MaxThings && d.aboutSize <= MaxText {
		d.about = append(d.about, name)
	}
}

// detail adds an argument. Text that is cut off anyway is not kept.
func (d *description) detail(name, value string) {
	d.details = append(d.details, name+"="+Quoted(cut(value, MaxText)))
}

// lines adds the input of group apply: how many changes it has, and which groups
// they are about, removed ones first: they are what somebody looks for later, and
// not all may fit. Whether the lines are right does not matter here.
func (d *description) lines(name, text string) {
	changes := 0
	var removed, others []string
	for line := range strings.Lines(text) {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		changes++
		switch {
		case len(fields) < 2:
		case fields[0] == "remove":
			removed = append(removed, fields[1])
		default:
			others = append(others, fields[1])
		}
	}
	seen := map[string]bool{}
	for _, group := range slices.Concat(removed, others) {
		if !seen[group] {
			seen[group] = true
			d.thing(group)
		}
	}
	d.detail(name, strconv.Itoa(changes))
}

// SoundsSecret reports whether a setting could hold a secret. gonn has none that
// does, only files with one. But an operator can take one for the other.
func SoundsSecret(setting string) bool {
	setting = strings.ToLower(setting)
	return strings.Contains(setting, "password") || strings.Contains(setting, "secret") || strings.Contains(setting, "token")
}

// quotesSecret reports whether text has one of the secrets, as it is or quoted.
func (d *description) quotesSecret(text string) bool {
	for _, secret := range d.secrets {
		if secret == "" {
			continue
		}
		forms := []string{secret, strconv.Quote(secret), strconv.QuoteToASCII(secret)}
		if encoded, err := json.Marshal(secret); err == nil {
			forms = append(forms, string(encoded))
		}
		for i, form := range forms {
			if i > 0 {
				form = form[1 : len(form)-1]
			}
			if strings.Contains(text, form) {
				return true
			}
		}
	}
	return false
}

// Quoted puts a value in quotes if its end would not be clear without them, as
// in the log.
func Quoted(value string) string {
	plain := func(r rune) bool { return r != ' ' && r != '"' && r != '=' && strconv.IsPrint(r) }
	if value != "" && !strings.ContainsFunc(value, func(r rune) bool { return !plain(r) }) {
		return value
	}
	return strconv.Quote(value)
}

// cut returns text as UTF-8 of at most size bytes, with a mark at the end if
// something is missing.
func cut(text string, size int) string {
	const mark = "…"
	if len(text) > size {
		end := max(size-len(mark), 0)
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end] + mark
	}
	return strings.ToValidUTF8(text, "?")
}
