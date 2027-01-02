package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/storage"
)

func storageCommand(site *string) *cobra.Command {
	storage := &cobra.Command{Use: "storage", Short: "Configure article storage"}
	buffer := &cobra.Command{Use: "buffer", Short: "Configure cyclic article buffers"}
	metabuf := &cobra.Command{Use: "metabuf", Short: "Configure metabufs, the ordered groups of buffers that rules name"}
	rule := &cobra.Command{Use: "rule", Short: "Configure first-match storage rules"}

	var capacity, member string
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Stage a new buffer as a member of a metabuf",
		Long: "Stage a new buffer as a member of a metabuf.\n\n" +
			"With --metabuf, the metabuf must exist in the proposed configuration.\n" +
			"Without it, the buffer joins the metabuf of its own name, which is\n" +
			"staged as well if it does not exist yet.\n\n" +
			"On storage sync, a new member of a metabuf that is in use goes\n" +
			"directly after the metabuf's current member and becomes current at\n" +
			"once. Filing continues during the sync, and no retained article is\n" +
			"overwritten until the new member has been filled once.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "storage.buffer.add", Args: []string{args[0], capacity, member}})
		},
	}
	add.Flags().StringVar(&capacity, "size", "", "preallocated capacity in KiB, MiB, or GiB")
	add.Flags().StringVar(&member, "metabuf", "", "metabuf to add the buffer to (default: the metabuf of the same name)")
	_ = add.MarkFlagRequired("size")
	buffer.AddCommand(add,
		bufferListCommand(site),
		withLongHelp(bufferLifecycleCommand(site, "retire", "Close a buffer to new writes", cobra.ExactArgs(1)),
			"Close a buffer to new writes and take it out of its metabuf's rotation,\n"+
				"without changing the rules that name the metabuf. Its articles stay\n"+
				"readable until the rest of the ring overwrites newer articles: the\n"+
				"wrap sweep and expiry then clear every article filed before the\n"+
				"metabuf's ring horizon, or past the posting cutoff, whichever comes\n"+
				"first. When it is the current member, the next active member becomes\n"+
				"current at once, and articles being filed go there. Retiring the last\n"+
				"active member of a metabuf is refused while a rule names the metabuf."),
		asks(bufferLifecycleCommand(site, "drain", "Expire all articles in a buffer and clear their references", cobra.ExactArgs(1)),
			func(cmd *cobra.Command, args []string) (string, error) {
				state, articles, found, err := bufferContents(cmd, *site, args[0])
				if !found {
					return fmt.Sprintf("Expire every article in buffer %s at once, so readers lose them", args[0]), err
				}
				return fmt.Sprintf("Expire the %d articles in %s buffer %s at once, so readers lose them", articles, state, args[0]), nil
			}),
		bufferRemoveCommand(site),
		&cobra.Command{
			Use:   "cleanup",
			Short: "Remove every retired buffer that is ready for removal",
			Long: "Remove every retired buffer that is ready for removal, that is, one\n" +
				"that no article references any more. Each removal is reported, and so\n" +
				"is each retired buffer left in place, with the reason.",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "storage.buffer.cleanup"})
			},
		},
	)

	metabuf.AddCommand(
		&cobra.Command{
			Use:   "add <name>",
			Short: "Stage an empty metabuf",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "storage.metabuf.add", Args: args})
			},
		},
		&cobra.Command{
			Use:   "remove <name>",
			Short: "Stage the removal of a metabuf without members or rules",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "storage.metabuf.remove", Args: args})
			},
		},
	)

	var patterns, destination, before string
	set := &cobra.Command{
		Use:   "set <name>",
		Short: "Stage a storage rule",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := control.Request{Action: "storage.rule.set", Args: []string{args[0], patterns, destination, before}}
			return runControlCommand(cmd, *site, req)
		},
	}
	set.Flags().StringVar(&patterns, "groups", "", "comma-separated group patterns")
	set.Flags().StringVar(&destination, "to", "", "metabuf name or trash")
	set.Flags().StringVar(&before, "before", "", "place the rule before this named rule")
	_ = set.MarkFlagRequired("groups")
	_ = set.MarkFlagRequired("to")
	rule.AddCommand(
		set,
		ruleListCommand(site),
		&cobra.Command{
			Use:   "remove <name>",
			Short: "Stage the removal of a rule",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "storage.rule.remove", Args: args})
			},
		},
	)
	storage.AddCommand(buffer, metabuf, rule, &cobra.Command{
		Use:   "expire",
		Short: "Clear expired articles, history, and delivery work",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "operator.expire"})
		},
	}, &cobra.Command{
		Use:   "check",
		Short: "Check the article store and the metadata database for damage",
		Long: "Check the two stores for damage while the daemon runs:\n\n" +
			"  metadata.sqlite   every page, with SQLite's PRAGMA quick_check\n" +
			"  articles.pebble   the checksum of every block of every table\n\n" +
			"Otherwise damage goes unnoticed until something reads the damaged place.\n" +
			"The log and the list of tables of the article store are checked at every\n" +
			"start, not here. The check reads all the files from disk, and prints how\n" +
			"long each store took.\n\n" +
			"Damage is reported and stops admission until a restart. The start then\n" +
			"refuses the damaged store, unless metadata.check-at-start is false.\n" +
			"Restore the store from a backup.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "storage.check"})
		},
	}, &cobra.Command{
		Use:   "sync",
		Short: "Preallocate new buffers and activate the proposed configuration",
		Long: "Preallocate new buffers and activate the proposed configuration.\n\n" +
			"A new member of a metabuf goes directly after the metabuf's current\n" +
			"member and becomes current at once, so filing continues in the new\n" +
			"capacity without deferring articles.\n\n" +
			"The new buffers have to leave disk.min-free (GONN_MIN_FREE) on the disk,\n" +
			"below which gonn takes no articles. Otherwise nothing changes, and the\n" +
			"changes stay staged.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "storage.sync"})
		},
	}, &cobra.Command{
		Use:   "discard",
		Short: "Drop all staged changes",
		Long: "Drop all staged changes to buffers, metabufs and rules. The storage in\n" +
			"effect stays as it is. What a sync that was cut short has made on the disk\n" +
			"for new buffers is deleted. Use it too if storage-proposed.yaml was edited\n" +
			"by hand and cannot be read any more.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "storage.discard"})
		},
	})
	return storage
}

// bufferListCommand lists the buffers, or with a name the articles that
// buffer retains; the two forms have different replies.
func bufferListCommand(site *string) *cobra.Command {
	return withJSONOutput(&cobra.Command{
		Use:   "list [<name>]",
		Short: "List buffers grouped by metabuf, or the retained articles of one buffer",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := control.Request{Action: "storage.buffer.list", Args: args}
			if len(args) == 1 {
				return runStructuredCommand[storage.RetainedArticles](cmd, *site, req)
			}
			return runStructuredCommand[storage.BufferList](cmd, *site, req)
		},
	})
}

func ruleListCommand(site *string) *cobra.Command {
	return withJSONOutput(&cobra.Command{
		Use:   "list",
		Short: "List active storage rules and staged changes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runStructuredCommand[storage.RuleList](cmd, *site, control.Request{Action: "storage.rule.list"})
		},
	})
}

func bufferLifecycleCommand(site *string, action, description string, validate cobra.PositionalArgs) *cobra.Command {
	usage := action + " <name>"
	return &cobra.Command{
		Use:   usage,
		Short: description,
		Args:  validate,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "storage.buffer." + action, Args: args})
		},
	}
}

func withLongHelp(cmd *cobra.Command, long string) *cobra.Command {
	cmd.Long = long
	return cmd
}

func bufferRemoveCommand(site *string) *cobra.Command {
	var automatic bool
	remove := &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove an empty retired buffer",
		Long: "Remove a retired buffer that is ready for removal, that is, one that no\n" +
			"article references any more. The removal takes effect at once.\n\n" +
			"With --automatic, a retired buffer that is not ready yet is marked for\n" +
			"automatic removal instead. The mark is kept in storage.yaml, and gonn\n" +
			"removes the buffer after the wrap sweep, expiry run, or drain that\n" +
			"clears its last article reference.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			action := "storage.buffer.remove"
			if automatic {
				action = "storage.buffer.autoremove"
			}
			return runControlCommand(cmd, *site, control.Request{Action: action, Args: args})
		},
	}
	remove.Flags().BoolVar(&automatic, "automatic", false, "if the buffer still holds articles, remove it once it is empty")
	return asks(remove, func(_ *cobra.Command, args []string) (string, error) {
		if automatic {
			return fmt.Sprintf("Delete buffer %s and its file, now or once it is empty", args[0]), nil
		}
		return fmt.Sprintf("Delete buffer %s and its file", args[0]), nil
	})
}

// syncPlan is what gonn storage sync would do, with the space on the disk.
type syncPlan struct {
	storage.SyncPlan
	// FreeBytes are free on the disk now. KeepFreeBytes of them have to stay free, or gonn
	// takes no more articles. FreeBytes is null if gonn cannot read it.
	FreeBytes     *int64 `json:"free_bytes"`
	KeepFreeBytes int64  `json:"keep_free_bytes"`
}

func (s *daemon) planSync(args []string) (syncPlan, error) {
	if len(args) != 0 {
		return syncPlan{}, errors.New("the plan takes no arguments")
	}
	room, roomErr := s.storageRoom()
	staged, err := s.storage.PlanSync(func(need int64) error { return checkRoom(need, room, roomErr) })
	plan := syncPlan{SyncPlan: staged, KeepFreeBytes: keptFree(s.runtime.MinFree)}
	if roomErr == nil {
		plan.FreeBytes = new(room + plan.KeepFreeBytes)
	}
	return plan, err
}

// checkRoom refuses new buffers that take need bytes if the disk has room for less, or
// if err says that nobody knows for how much.
func checkRoom(need, room int64, err error) error {
	if err != nil {
		return &storage.Fault{Words: "gonn cannot read how much space is free on the disk, so it makes no new buffers; the changes stay staged",
			Err: fmt.Errorf("free space of the storage directory: %w", err)}
	}
	if need <= room {
		return nil
	}
	return fmt.Errorf("too little space: the new buffers take %s, and the disk has room for %s above disk.min-free (GONN_MIN_FREE)",
		formatBytes(uint64(need)), formatBytes(uint64(max(room, 0))))
}

// shownPlan reads the only argument of storage.sync and storage.discard, which may be
// missing.
func shownPlan(args []string) (string, error) {
	switch len(args) {
	case 0:
		return "", nil
	case 1:
		return args[0], nil
	}
	return "", errors.New("expected no more than the plan that was shown")
}

func (s *daemon) syncStorage(ctx context.Context, args []string) (string, error) {
	shown, err := shownPlan(args)
	if err != nil {
		return "", err
	}
	if err := s.storage.Sync(ctx, shown, func(need int64) error {
		room, err := s.storageRoom()
		return checkRoom(need, room, err)
	}); err != nil {
		return "", err
	}
	return "synced storage configuration\n", nil
}
