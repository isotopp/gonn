package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"gonn/internal/control"
	"gonn/internal/groups"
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
	junk.AddCommand(junkEnableCommand(site), &cobra.Command{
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
// is refused here, before anything is made.
func (s *daemon) junkSize(args []string) (int64, error) {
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
// allocates the buffer. If junk cannot be switched on, the new buffer goes again.
func (s *daemon) enableJunk(ctx context.Context, args []string) (string, error) {
	size, err := s.junkSize(args)
	if err != nil {
		return "", err
	}
	made, err := s.storage.MakeJunkBuffer(ctx, size, site.JunkBufferBytes, s.roomForBuffer)
	if err != nil {
		return "", err
	}
	set, err := s.handle(ctx, control.Request{Action: "config.set", Args: []string{junkSetting, "true"}})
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
func (s *daemon) disableJunk(ctx context.Context, args []string) (string, error) {
	if len(args) != 0 {
		return "", errors.New("disable takes no arguments")
	}
	out, err := s.handle(ctx, control.Request{Action: "config.set", Args: []string{junkSetting, "false"}})
	if err != nil || s.config().Articles.Junk {
		return out, err
	}
	for _, buffer := range s.storage.Active().JunkBuffers() {
		out += fmt.Sprintf("kept buffer %[1]s of %[2]s; to delete it and its articles:\n"+
			"  gonn storage buffer retire %[1]s\n  gonn storage buffer drain %[1]s\n  gonn storage buffer remove %[1]s\n", buffer.Name, buffer.Size)
	}
	return out, nil
}
