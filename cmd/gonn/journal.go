package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/journal"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/site"
)

// reportingJournal is the metadata store as the journal. An entry that the store cannot
// write counts as every other write to it: if it failed for good, gonn takes no more
// articles until a restart. An entry that had to wait too long does not count.
type reportingJournal struct {
	*metadata.Store
	state *admissionstate.Tracker
}

func (j reportingJournal) AddJournalEntry(ctx context.Context, entry metadata.JournalEntry) error {
	err := j.Store.AddJournalEntry(ctx, entry)
	j.state.ControlWrite(err)
	return err
}

func (j reportingJournal) PutFailedLogins(ctx context.Context, entries []*metadata.JournalEntry) error {
	err := j.Store.PutFailedLogins(ctx, entries)
	j.state.ControlWrite(err)
	return err
}

func (j reportingJournal) ForgetReaderLogins(ctx context.Context, name string) error {
	err := j.Store.ForgetReaderLogins(ctx, name)
	j.state.ControlWrite(err)
	return err
}

// journalWait is how long a reply waits for its journal entry. The command waits
// for control.Timeout, and must not miss what its action did.
const journalWait = 2 * time.Second

// An action that was stopped has an error that begins with one of these.
const (
	stoppedByAdmin  = "stopped by " // With the name, as adminapi says it.
	stoppedWithGonn = "stopped with gonn"
)

// wasStopped says whether the error of an entry is that somebody stopped the action,
// and not that it failed.
func wasStopped(failure string) bool {
	return strings.HasPrefix(failure, stoppedByAdmin) || strings.HasPrefix(failure, stoppedWithGonn)
}

// enterResult enters a change or a check that ended with output, or with err. If the end
// of ctx cut it short, the entry says why ctx ended: gonn was told to stop, or an admin
// stopped the job.
func (s *daemon) enterResult(ctx context.Context, by string, req control.Request, output string, err error, named ...string) {
	failure := ""
	if err != nil {
		output = ""
		failure = err.Error()
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			failure = stopText(failure, cause.Error(), errors.Is(err, context.Canceled))
		}
	}
	s.enter(ctx, by, req, output, failure, named...)
}

// stopText puts the cause into the error of an action whose context has ended. If that
// is why it ended, the cause comes first.
func stopText(failure, cause string, stopped bool) string {
	canceled := context.Canceled.Error()
	if !stopped { // Such as damage that was found before.
		return strings.ReplaceAll(failure, canceled, cause)
	}
	if !strings.HasPrefix(cause, stoppedByAdmin) {
		cause = stoppedWithGonn + " (" + cause + ")"
	}
	if rest := strings.TrimPrefix(strings.ReplaceAll(failure, ": "+canceled, ""), canceled); rest != "" {
		return cause + ": " + rest
	}
	return cause
}

// enter writes a change or a check that by asked for to the log and the journal, whether it
// worked with output or failed with the error failure. named are the things that the action
// named itself, and ctx may have what it changed (control.NoteChange). If the journal cannot
// be written, it logs that, and the change stands. It takes no lock of the daemon, and the
// caller holds none.
func (s *daemon) enter(ctx context.Context, by string, req control.Request, output, failure string, named ...string) {
	what := control.Describe(req, failure, site.IsSetting, named...).WithResult(req.Action, output)
	entry := metadata.JournalEntry{At: time.Now(), By: by, User: control.User(ctx), Action: req.Action,
		About: what.About, AboutCount: what.Count, Details: what.Details, Error: what.Error}
	entry.Old, entry.New = control.NotedChange(ctx)
	result := "done"
	if entry.Error != "" {
		result = entry.Error
	}
	who := whoText(by, entry.User)
	if action, _ := control.ActionOf(req.Action); action.Effect == control.Checks {
		slog.Info("site checked", "by", who, "action", entry.Action, "result", result)
	} else {
		slog.Info("site changed", "by", who, "action", entry.Action, "about", aboutText(entry.About, entry.AboutCount), "result", result)
	}
	// The change has happened, also if gonn is told to stop now.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), journalWait)
	defer cancel()
	if err := s.journal.AddJournalEntry(ctx, entry); err != nil {
		slog.Warn("write the journal of changes", "action", entry.Action, "error", err)
	}
}

// whoText is by, with the user of a command if that is known.
func whoText(by, user string) string {
	if user == "" {
		return by
	}
	return by + " (" + user + ")"
}

// aboutText is what a change is about, on one line. count is the number of all
// things, of which about has the first.
func aboutText(about []string, count int) string {
	text := strings.Join(about, ", ")
	if more := count - len(about); more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

// changeLog is the reply of gonn admin log.
type changeLog struct {
	Entries []loggedChange `json:"entries"`
}

type loggedChange struct {
	ID int64 `json:"id"`
	// Kind is one of journalKinds, but for allKinds.
	Kind metadata.JournalKind `json:"kind"`
	Time time.Time            `json:"time"`
	By   string               `json:"by"`
	// User is who ran the command, as the command said, if By is a command and it is known.
	User   string `json:"user,omitempty"`
	Action string `json:"action"`
	// About has the first things that the change is about, and AboutCount the
	// number of all.
	About      []string `json:"about"`
	AboutCount int      `json:"about_count"`
	Details    string   `json:"details"`
	// Error is why the change failed, and left out if it did not.
	Error string `json:"error,omitempty"`
	// Stopped is set if somebody stopped it, which Error then says.
	Stopped bool `json:"stopped,omitempty"`
	// Old and New are what the change replaced, and with what, if gonn knows that.
	Old string `json:"old,omitempty"`
	New string `json:"new,omitempty"`
	// Service and Address say where somebody logged in, and from where.
	Service string `json:"service,omitempty"`
	Address string `json:"address,omitempty"`
	// Count is how many logins the entry stands for, if it can be more than one, and Until
	// the time of the last. Time is then that of the first.
	Count int       `json:"count,omitempty"`
	Until time.Time `json:"until,omitzero"`
}

// detailsText is all that an entry says besides the other columns.
func (c loggedChange) detailsText() string {
	var parts []string
	add := func(name, value string) { parts = append(parts, name+"="+control.Quoted(value)) }
	if c.Details != "" {
		parts = append(parts, c.Details)
	}
	if c.Service != "" {
		add("service", c.Service)
	}
	if c.Address != "" {
		add("address", c.Address)
	}
	if c.Count != 0 {
		add("count", strconv.Itoa(c.Count))
	}
	if !c.Until.IsZero() {
		add("until", c.Until.Format(time.RFC3339))
	}
	if c.Old != "" {
		add("old", c.Old)
	}
	if c.New != "" {
		add("new", c.New)
	}
	return strings.Join(parts, " ")
}

// Text has a line for each entry. What is empty is a dash, so that each line has
// the same columns.
func (l changeLog) Text() string {
	if len(l.Entries) == 0 {
		return "no entries\n"
	}
	column := func(text string) string {
		if text == "" {
			return "-"
		}
		return printable(text)
	}
	var out strings.Builder
	for _, entry := range l.Entries {
		result := "done"
		if entry.Stopped {
			result = printable(entry.Error)
		} else if entry.Error != "" {
			result = "failed: " + printable(entry.Error)
		}
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%s\t%s\n", entry.Time.Format(time.RFC3339), column(whoText(entry.By, entry.User)), column(entry.Action),
			column(aboutText(entry.About, entry.AboutCount)), column(entry.detailsText()), result)
	}
	return out.String()
}

// printable puts text in quotes if it has characters that a terminal acts on, such
// as a line break. Strangers choose some names.
func printable(text string) string {
	if strings.ContainsFunc(text, func(r rune) bool { return !strconv.IsPrint(r) }) {
		return strconv.Quote(text)
	}
	return text
}

// readJournal lists entries of the journal, the latest first. args are the
// account, the thing and the limit, and after them pairs of an option and its value:
// kind, action, since, until (times as in RFC 3339) and before (the ID of an entry). What
// is empty takes all, but for the kind, which is then that of an action of logins, and else
// every change of the site, by somebody or by gonn itself. So failed logins, which a
// stranger can cause, are only in a list that was asked for them.
func (s *daemon) readJournal(ctx context.Context, args []string) (changeLog, error) {
	if len(args) < 3 || len(args)%2 == 0 {
		return changeLog{}, errors.New("expected an account, a thing, a limit, and options with their values")
	}
	limit, err := strconv.Atoi(args[2])
	if err != nil || limit < 1 {
		return changeLog{}, fmt.Errorf("the limit must be a positive number, not %q", args[2])
	}
	filter, kind := metadata.JournalFilter{By: args[0], About: args[1], Limit: limit}, ""
	for i := 3; i < len(args); i += 2 {
		name, value := args[i], args[i+1]
		var err error
		switch name {
		case "kind":
			kind = value
		case "action":
			filter.Action = value
		case "since":
			filter.Since, err = journalTime(name, value)
		case "until":
			filter.Until, err = journalTime(name, value)
		case "before":
			if value == "" {
				continue
			}
			if filter.Before, err = strconv.ParseInt(value, 10, 64); err != nil || filter.Before < 1 {
				err = fmt.Errorf("%s must be the id of an entry, not %q", name, value)
			}
		default:
			err = fmt.Errorf("unknown option %q", name)
		}
		if err != nil {
			return changeLog{}, err
		}
	}
	if kind == "" {
		if of, found := journal.KindOf(filter.Action); found {
			kind = string(of)
		}
	}
	if filter.Kinds, err = kindsOf(kind); err != nil {
		return changeLog{}, err
	}
	entries, err := s.controls.Journal(ctx, filter)
	if err != nil {
		return changeLog{}, err
	}
	shown := func(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }
	log := changeLog{Entries: make([]loggedChange, 0, len(entries))}
	for _, entry := range entries {
		log.Entries = append(log.Entries, loggedChange{ID: entry.ID, Kind: entry.Kind, Time: shown(entry.At), By: entry.By, User: entry.User,
			Action: entry.Action, About: entry.About, AboutCount: entry.AboutCount, Details: entry.Details, Error: entry.Error, Stopped: wasStopped(entry.Error),
			Old: entry.Old, New: entry.New, Service: entry.Service, Address: entry.Address, Count: entry.Count, Until: shown(entry.Until)})
	}
	return log, nil
}

// journalKinds has what the option kind can be, and which entries that takes.
var journalKinds = map[string][]metadata.JournalKind{
	"":                                {metadata.ChangeEntry, metadata.OwnEntry},
	string(metadata.ChangeEntry):      {metadata.ChangeEntry},
	string(metadata.OwnEntry):         {metadata.OwnEntry},
	string(metadata.LoginEntry):       {metadata.LoginEntry},
	string(metadata.FailedLoginEntry): {metadata.FailedLoginEntry},
	"all":                             nil,
}

func kindsOf(name string) ([]metadata.JournalKind, error) {
	kinds, found := journalKinds[name]
	if !found {
		return nil, fmt.Errorf("the kind must be change, own, login, failed-login or all, not %q", name)
	}
	return kinds, nil
}

// journalTime reads a time of the action admin.log. An empty one is the zero time.
func journalTime(name, text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s must be a time such as 2026-12-30T14:00:00Z, not %q", name, text)
	}
	return t, nil
}

// parseLogTime reads the flag name of gonn admin log, and returns the time for the
// action. The daemon may have another time zone, so a date is resolved here.
func parseLogTime(name, text string, now time.Time) (string, error) {
	if text == "" {
		return "", nil
	}
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t, err = time.ParseInLocation(time.DateOnly, text, now.Location())
	}
	if err != nil {
		var ago time.Duration
		if ago, err = time.ParseDuration(text); err == nil && ago > 0 {
			t = now.Add(-ago)
		} else {
			return "", usageErrorf("--%s must be a time such as 2026-12-30T14:00:00Z, a date such as 2026-12-30, or a duration before now such as 24h, not %q", name, text)
		}
	}
	return t.UTC().Format(time.RFC3339), nil
}

func adminLogCommand(site *string) *cobra.Command {
	var kind, by, about, action, since, until string
	var before int64
	var limit int
	log := withJSONOutput(&cobra.Command{
		Use:   "log",
		Short: "List the changes of the site, the latest first",
		Long: `List the changes of the site from the journal, the latest first, one per line:
time, who, action, what it is about, details, and whether it worked, separated
by tabs. "command" stands for whoever ran a gonn command, and "command (alice)" for
alice, as sudo told the command. gonn cannot check that name.

Actions that failed are listed too, and so are "gonn storage check" and "gonn
mail check", which change nothing. The journal never has a password, and of
long input only the size, or the number of changes and the first groups, removed
ones before the others. The log of gonn has all removed groups. "old" and "new" in
the details are the value before a change and after it, of a password only that
it changed.

--kind chooses what is listed:

  change         what somebody changed or checked
  own            what gonn changed by itself
  login          logins
  failed-login   failed logins
  all            all of these

Without it, the list has the changes by somebody and by gonn itself, or with an
--action of logins, such as login, the entries of that. The journal keeps
the last ` + strconv.Itoa(metadata.MaxJournalEntries) + ` entries of each of these two kinds, and logins for ` + strconv.Itoa(int(metadata.JournalAge/(24*time.Hour))) + ` days.

--since and --until take a time such as 2026-12-30T14:00:00Z, a date, which is
its midnight here, or a duration such as 24h, which is so long before now.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if _, err := kindsOf(kind); err != nil {
				return usageErrorf("%v", err)
			}
			now := time.Now()
			from, err := parseLogTime("since", since, now)
			if err != nil {
				return err
			}
			to, err := parseLogTime("until", until, now)
			if err != nil {
				return err
			}
			args := []string{by, about, strconv.Itoa(limit), "action", action, "since", from, "until", to}
			if kind != "" {
				args = append(args, "kind", kind)
			}
			if cmd.Flags().Changed("before") {
				args = append(args, "before", strconv.FormatInt(before, 10))
			}
			return runStructuredCommand[changeLog](cmd, *site, control.Request{Action: "admin.log", Args: args})
		},
	})
	log.Flags().StringVar(&kind, "kind", "", "only entries of this `kind`: change, own, login, failed-login or all")
	log.Flags().StringVar(&by, "by", "", "only changes by this `name`; command finds those of all commands")
	log.Flags().StringVar(&about, "about", "", "only changes of this `thing`, such as a group, peer, reader or setting")
	log.Flags().StringVar(&action, "action", "", "only this `action`, such as group.add")
	log.Flags().StringVar(&since, "since", "", "only changes at or after this `time`")
	log.Flags().StringVar(&until, "until", "", "only changes before this `time`")
	log.Flags().Int64Var(&before, "before", 0, "only entries before the one with this `id`, which the JSON output has")
	log.Flags().IntVar(&limit, "limit", 50, "list at most this many, the latest")
	return log
}
