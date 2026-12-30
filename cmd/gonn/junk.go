package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"gonn/internal/control"
	"gonn/internal/groups"
	"gonn/internal/junklist"
	"gonn/internal/site"
	"gonn/internal/sitefile"
)

// junkPlan is what switching the group junk on would do.
type junkPlan struct {
	// BufferBytes is the size of the buffer to make, or 0 if there is one.
	BufferBytes int64 `json:"buffer_bytes"`
}

func groupJunkCommand(site *string) *cobra.Command {
	junk := &cobra.Command{Use: "junk", Short: "Keep articles for groups that the site does not carry"}
	junk.AddCommand(junkAddCommand(site), junkRemoveCommand(site), junkListCommand(site), junkEnableCommand(site), &cobra.Command{
		Use:   "disable",
		Short: "Reject articles for unknown groups, and keep the buffer",
		Long: `Set articles.junk to false, so that articles that name no carried group are
rejected. The buffer keeps its space; the output says how to get it back.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "group.junk.disable"})
		},
	})
	return junk
}

func junkEnableCommand(siteDir *string) *cobra.Command {
	var size string
	args := func() []string {
		if size == "" {
			return nil
		}
		return []string{size}
	}
	enable := &cobra.Command{
		Use:   "enable",
		Short: "File articles for unknown groups in the group junk",
		Long: `Set articles.junk to true, so that articles of peers that name no carried
group are filed in the group junk. If that has no buffer, make one first, at
once and without storage sync. Its space is taken from the disk in full, and
new articles overwrite the oldest ones when it is full.

An active buffer in the metabuf junk is used as it is, and what is in it is
overwritten in time. The command changes nothing if a storage rule uses that
metabuf, if the site carries a group called junk, or, when it has to make a
buffer, if other storage changes are staged or the disk has too little room
above disk.min-free.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *siteDir, control.Request{Action: "group.junk.enable", Args: args()})
		},
	}
	enable.Flags().StringVar(&size, "size", "", "size of a new buffer in KiB, MiB, or GiB (default "+sitefile.FormatCapacity(site.JunkBufferBytes)+")")
	return asks(enable, func(cmd *cobra.Command, _ []string) (string, error) {
		plan, err := structuredReply[junkPlan](cmd, *siteDir, control.Request{Action: "group.junk.plan", Args: args()})
		if err != nil || plan.BufferBytes == 0 {
			return "", err
		}
		return "Make a buffer of " + sitefile.FormatCapacity(plan.BufferBytes) + " on the disk for articles of unknown groups", nil
	})
}

// junkSize reads the only argument of group.junk.enable and group.junk.plan. No
// argument is 0, which selects the default. A site with an ordinary group junk
// is refused here, before anything is made. So is one with changes to site.yaml
// that are not loaded.
func (s *daemon) junkSize(args []string) (int64, error) {
	s.mu.Lock()
	err := s.checkConfigLoaded()
	s.mu.Unlock()
	if err != nil {
		return 0, err
	}
	if _, carried := s.admission.State().Groups.Lookup(groups.Junk); carried {
		return 0, errors.New("the site carries a group called junk; remove it first")
	}
	switch len(args) {
	case 0:
		return 0, nil
	case 1:
		return sitefile.ParseCapacity(args[0])
	default:
		return 0, errors.New("expected at most the size of the buffer")
	}
}

// planJunk says what enableJunk would do, or why it would refuse.
func (s *daemon) planJunk(args []string) (junkPlan, error) {
	size, err := s.junkSize(args)
	if err != nil {
		return junkPlan{}, err
	}
	bytes, err := s.storage.CheckJunkBuffer(size, site.JunkBufferBytes, s.roomForBuffer)
	return junkPlan{BufferBytes: bytes}, err
}

// roomForBuffer says whether a buffer of size bytes leaves gonn enough free
// space to take articles.
func (s *daemon) roomForBuffer(size int64) error {
	room, err := s.storageRoom()
	if err != nil {
		return fmt.Errorf("free space of the storage directory: %w", err)
	}
	if size > room {
		return fmt.Errorf("too little space for a buffer of %s: the disk has room for %s above disk.min-free (GONN_MIN_FREE)",
			sitefile.FormatCapacity(size), formatBytes(uint64(max(room, 0))))
	}
	return nil
}

// enableJunk makes the buffer of the group junk if there is none, and switches
// junk on. It holds neither the mutex nor the readers' posts while the disk
// allocates the buffer. If junk cannot be switched on, the new buffer goes again,
// unless site.yaml has it switched on all the same.
func (s *daemon) enableJunk(ctx context.Context, by string, args []string) (string, error) {
	size, err := s.junkSize(args)
	if err != nil {
		return "", err
	}
	made, err := s.storage.MakeJunkBuffer(ctx, size, site.JunkBufferBytes, s.roomForBuffer)
	if err != nil {
		return "", err
	}
	set, err := s.handle(ctx, by, control.Request{Action: "config.set", Args: []string{junkSetting, "true"}})
	if errors.Is(err, sitefile.ErrNotSynced) {
		// site.yaml says that junk is on, so the buffer has to stay.
		return "", refuseFor("the group junk has a buffer, and site.yaml switches it on, but the disk did not confirm that; run gonn reload to use it", err)
	}
	if err != nil {
		if made != "" {
			if undo := s.storage.UndoJunkBuffer(context.WithoutCancel(ctx), made); undo != nil {
				err = errors.Join(err, fmt.Errorf("the new buffer %s could not be removed: %w", made, undo))
			}
		}
		return "", err
	}
	var out strings.Builder
	for _, buffer := range s.storage.Active().JunkBuffers() {
		verb := "use"
		if buffer.Name == made {
			verb = "made"
		}
		fmt.Fprintf(&out, "%s buffer %s of %s\n", verb, buffer.Name, buffer.Size)
	}
	return out.String() + set, nil
}

// disableJunk switches junk off, and says how to get the space of its buffers
// back. It does not say so while a flag or variable keeps junk on.
func (s *daemon) disableJunk(ctx context.Context, by string, args []string) (string, error) {
	if len(args) != 0 {
		return "", errors.New("disable takes no arguments")
	}
	out, err := s.handle(ctx, by, control.Request{Action: "config.set", Args: []string{junkSetting, "false"}})
	if err != nil || s.config().Articles.Junk {
		return out, err
	}
	for _, buffer := range s.storage.Active().JunkBuffers() {
		out += fmt.Sprintf("kept buffer %[1]s of %[2]s; to delete it and its articles:\n"+
			"  gonn storage buffer retire %[1]s\n  gonn storage buffer drain %[1]s\n  gonn storage buffer remove %[1]s\n", buffer.Name, buffer.Size)
	}
	return out, nil
}

func junkAddCommand(site *string) *cobra.Command {
	return &cobra.Command{
		Use:   "add <pattern>...",
		Short: "Decide against unknown groups, by name or by hierarchy",
		Long: `Add group patterns to the junk list, such as alt.example or alt.example.*.
An article that names only groups on the list is rejected, also with junk on,
and gonn does not propose the groups. A newgroup that waits for one of them is
dismissed. A pattern with ! is an exception, such as
'!alt.example.good'; the pattern with the most components counts.

The list never affects a group that the site carries, and "group add" creates a
group in spite of it. It is kept in junk-groups.txt in the site directory.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "group.junk.add", Args: args})
		},
	}
}

func junkRemoveCommand(site *string) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <pattern>...",
		Short: "Take patterns off the junk list",
		Long: `Take patterns off the junk list, as "group junk list" shows them. Articles
that arrive from then on count again for the groups that they covered.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "group.junk.remove", Args: args})
		},
	}
}

// junkPatterns and junkSubscription are the two forms of the junk list. The
// daemon sends both together, as a junkList, with a word for the web admin interface
// on whether it keeps the articles that the list is about.
type (
	junkPatterns struct {
		Patterns []string `json:"patterns"`
	}
	junkSubscription struct {
		Subscription string `json:"subscription"`
	}
	junkList struct {
		junkPatterns
		junkSubscription
		// NotKept says why articles for unknown groups are rejected, or is empty.
		NotKept string `json:"not_kept,omitempty"`
	}
)

func (l junkPatterns) Text() string {
	if len(l.Patterns) == 0 {
		return "the junk list is empty\n"
	}
	return strings.Join(l.Patterns, "\n") + "\n"
}

func (l junkSubscription) Text() string {
	if l.Subscription == "" {
		return ""
	}
	return l.Subscription + "\n"
}

func junkListCommand(site *string) *cobra.Command {
	var subscription bool
	list := withJSONOutput(&cobra.Command{
		Use:   "list",
		Short: "List the patterns of the junk list",
		Long: `List the patterns of the junk list, one per line.

With --as-subscription, print it on one line as exclusions, for the end of the
subscription that a peer has for this site: only that saves the transfer. The
line works in a gonn (peer subscription) and in the newsfeeds file of INN.
Groups that the site carries although an exclusion covers them are named at the
end, so that the peer still sends them.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			request := control.Request{Action: "group.junk.list"}
			if subscription {
				return runStructuredCommand[junkSubscription](cmd, *site, request)
			}
			return runStructuredCommand[junkPatterns](cmd, *site, request)
		},
	})
	list.Flags().BoolVar(&subscription, "as-subscription", false, "print exclusions for the subscription at a peer")
	return list
}

func (s *daemon) listJunk(args []string) (junkList, error) {
	if len(args) != 0 {
		return junkList{}, errors.New("list takes no arguments")
	}
	s.mu.Lock()
	list := s.junkList
	s.mu.Unlock()
	patterns := list.Patterns()
	if patterns == nil {
		patterns = []string{} // JSON has a list in any case.
	}
	reply := junkList{junkPatterns: junkPatterns{patterns}, junkSubscription: junkSubscription{list.Subscription(s.carriedGroups())}}
	if err := s.admission.State().JunkOff(); err != nil {
		reply.NotKept = err.Error()
	}
	return reply, nil
}

// carriedGroups returns the names of the groups that the site carries.
func (s *daemon) carriedGroups() []string {
	var names []string
	for _, group := range s.admission.Groups().Entries() {
		names = append(names, group.Name)
	}
	return names
}

// useJunkList requires the daemon's mutex, or runs before the daemon serves. It
// puts a list to use that was read from the file, and dismisses the newgroups
// that wait for its groups: the file can have changed by hand, or gonn can have
// stopped before it dismissed them. If that fails, the list holds all the same.
func (s *daemon) useJunkList(list junklist.List) {
	s.junkList = list
	s.admission.PublishJunkList(list)
	_, _ = s.dismissJunked()
}

// dismissJunked dismisses the newgroups that wait for groups on the junk list, and
// returns their number. It logs an error. It takes the groups lock.
func (s *daemon) dismissJunked() (int, error) {
	dismissed, err := s.admission.DismissJunked(context.Background())
	if err != nil {
		slog.Warn("dismiss the pending newgroups for groups on the junk list", "error", err)
	}
	return dismissed, err
}

// saveJunkList requires the daemon's mutex. It writes a changed junk list and
// puts it to use, and returns how many counted groups it has. A file that
// somebody changed since gonn read it is left alone.
func (s *daemon) saveJunkList(next junklist.List) (removed int, err error) {
	if err := sitefile.CheckLoaded(sitefile.Path(s.site, junklist.File), func() (bool, error) {
		file, err := junklist.Load(s.site)
		return file.SameText(s.junkList), err
	}); err != nil {
		return 0, err
	}
	if err := next.Save(s.site); err != nil {
		return 0, err
	}
	s.junkList = next
	return s.admission.PublishJunkList(next), nil
}

// addJunk requires the daemon's mutex. It adds all patterns or none, and says
// what they cover.
func (s *daemon) addJunk(args []string) (string, error) {
	patterns, err := junklist.Split(args)
	if err != nil {
		return "", err
	}
	next, added, err := s.junkList.Add(patterns)
	if err != nil {
		return "", err
	}
	return s.putOnJunkList(next, added)
}

// putOnJunkList requires the daemon's mutex. next is the junk list with the
// patterns added. The newgroups that wait for its groups are dismissed, also if
// nothing was added. If that fails, the list holds all the same.
func (s *daemon) putOnJunkList(next junklist.List, added []string) (string, error) {
	var out strings.Builder
	if len(added) == 0 {
		out.WriteString("nothing to add, the junk list has that already\n")
	} else if err := s.describeAdded(&out, next, added); err != nil {
		return "", err
	}
	dismissed, err := s.dismissJunked()
	if err != nil {
		fmt.Fprintf(&out, "the newgroups for these groups are still on the review list: %v\n", err)
	} else if dismissed > 0 {
		fmt.Fprintf(&out, "newgroups dismissed: %d\n", dismissed)
	}
	return out.String(), nil
}

// describeAdded requires the daemon's mutex. It saves the junk list next and
// writes what the patterns added cover.
func (s *daemon) describeAdded(out *strings.Builder, next junklist.List, added []string) error {
	covered, _, err := junklist.List{}.Add(added)
	if err != nil {
		return err
	}
	removed, err := s.saveJunkList(next)
	if err != nil {
		return err
	}
	for _, pattern := range added {
		fmt.Fprintf(out, "added %s\n", pattern)
	}
	if slices.Contains(added, "*") {
		out.WriteString("* covers every group that the site does not carry; without exceptions, gonn proposes no group any more\n")
	}
	if removed > 0 {
		fmt.Fprintf(out, "unknown groups no longer counted: %d\n", removed)
	}
	carried := slices.DeleteFunc(s.carriedGroups(), func(name string) bool { return !covered.Match(name) })
	if len(carried) > 0 {
		fmt.Fprintf(out, "carried groups that match and stay as they are: %d, such as %s\n", len(carried), carried[0])
	}
	return nil
}

// removeJunk requires the daemon's mutex. It removes all patterns or none.
func (s *daemon) removeJunk(args []string) (string, error) {
	patterns, err := junklist.Split(args)
	if err != nil {
		return "", err
	}
	next, err := s.junkList.Remove(patterns)
	if err != nil {
		return "", err
	}
	if _, err := s.saveJunkList(next); err != nil {
		return "", err
	}
	var out strings.Builder
	for _, pattern := range patterns {
		fmt.Fprintf(&out, "removed %s\n", pattern)
	}
	return out.String(), nil
}
