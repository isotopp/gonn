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

	"gonn/internal/control"
	"gonn/internal/metadata"
)

// journal takes the entries of changes. It is the metadata store, or a stand-in
// in tests.
type journal interface {
	AddJournalEntry(ctx context.Context, entry metadata.JournalEntry) error
}

// journalWait is how long a reply waits for its journal entry. The command waits
// for control.Timeout, and must not miss what its action did.
const journalWait = 2 * time.Second

// enterResult enters a change that ended with err. If the end of ctx cut it short, the
// entry says why ctx ended: gonn was told to stop, or an admin stopped the job.
func (s *daemon) enterResult(ctx context.Context, by string, req control.Request, err error) {
	failure := ""
	if err != nil {
		failure = err.Error()
		if cause := context.Cause(ctx); cause != nil {
			failure = strings.ReplaceAll(failure, context.Canceled.Error(), cause.Error())
		}
	}
	s.enter(ctx, by, req, failure)
}

// enter writes a change that by asked for to the log and the journal, whether it
// worked or failed with the error failure. If the journal cannot be written, it
// logs that, and the change stands. It takes no lock of the daemon, and the
// caller holds none.
func (s *daemon) enter(ctx context.Context, by string, req control.Request, failure string) {
	what := control.Describe(req, failure)
	entry := metadata.JournalEntry{At: time.Now(), By: by, Action: req.Action,
		About: what.About, AboutCount: what.Count, Details: what.Details, Error: what.Error}
	result := "done"
	if entry.Error != "" {
		result = entry.Error
	}
	slog.Info("site changed", "by", by, "action", entry.Action, "about", aboutText(entry.About, entry.AboutCount), "result", result)
	// The change has happened, also if gonn is told to stop now.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), journalWait)
	defer cancel()
	if err := s.journal.AddJournalEntry(ctx, entry); err != nil {
		slog.Warn("write the journal of changes", "action", entry.Action, "error", err)
	}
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
	ID     int64     `json:"id"`
	Time   time.Time `json:"time"`
	By     string    `json:"by"`
	Action string    `json:"action"`
	// About has the first things that the change is about, and AboutCount the
	// number of all.
	About      []string `json:"about"`
	AboutCount int      `json:"about_count"`
	Details    string   `json:"details"`
	// Error is why the change failed, and left out if it did not.
	Error string `json:"error,omitempty"`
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
		if entry.Error != "" {
			result = "failed: " + printable(entry.Error)
		}
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%s\t%s\n", entry.Time.Format(time.RFC3339), column(entry.By), column(entry.Action),
			column(aboutText(entry.About, entry.AboutCount)), column(entry.Details), result)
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
// account, the thing and the limit; an empty account or thing takes all.
func (s *daemon) readJournal(ctx context.Context, args []string) (changeLog, error) {
	if len(args) != 3 {
		return changeLog{}, errors.New("expected an account, a thing and a limit")
	}
	limit, err := strconv.Atoi(args[2])
	if err != nil || limit < 1 {
		return changeLog{}, fmt.Errorf("the limit must be a positive number, not %q", args[2])
	}
	entries, err := s.controls.Journal(ctx, metadata.JournalFilter{By: args[0], About: args[1], Limit: limit})
	if err != nil {
		return changeLog{}, err
	}
	log := changeLog{Entries: make([]loggedChange, 0, len(entries))}
	for _, entry := range entries {
		log.Entries = append(log.Entries, loggedChange{ID: entry.ID, Time: entry.At.UTC().Truncate(time.Second), By: entry.By,
			Action: entry.Action, About: entry.About, AboutCount: entry.AboutCount, Details: entry.Details, Error: entry.Error})
	}
	return log, nil
}

func adminLogCommand(site *string) *cobra.Command {
	var by, about string
	var limit int
	log := withJSONOutput(&cobra.Command{
		Use:   "log",
		Short: "List the changes of the site, the latest first",
		Long: `List the changes of the site from the journal, the latest first, one per line:
time, who, action, what it is about, details, and whether it worked, separated
by tabs. "command" stands for whoever ran a gonn command.

Actions that failed are listed too. The journal never has a password, and of
long input only the size, or the number of changes and the first groups. It
keeps the last ` + strconv.Itoa(metadata.MaxJournalEntries) + ` entries.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runStructuredCommand[changeLog](cmd, *site, control.Request{Action: "admin.log", Args: []string{by, about, strconv.Itoa(limit)}})
		},
	})
	log.Flags().StringVar(&by, "by", "", "only changes by this `name`")
	log.Flags().StringVar(&about, "about", "", "only changes of this `thing`, such as a group, peer, reader or setting")
	log.Flags().IntVar(&limit, "limit", 50, "list at most this many, the latest")
	return log
}
