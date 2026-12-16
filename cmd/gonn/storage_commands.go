package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"gonn/internal/admissionstate"
	"gonn/internal/control"
	"gonn/internal/metadata"
	"gonn/internal/storage"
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
		&cobra.Command{
			Use:   "list",
			Short: "List active storage rules and staged changes",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "storage.rule.list"})
			},
		},
		&cobra.Command{
			Use:   "remove <name>",
			Short: "Stage the removal of a rule",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "storage.rule.remove", Args: args})
			},
		},
	)
	storage.AddCommand(buffer, metabuf, rule, expiryCommand(site), &cobra.Command{
		Use:   "check",
		Short: "Check every page of the metadata database",
		Long: "Check every page of the metadata database, metadata.sqlite, with SQLite's\n" +
			"PRAGMA quick_check. It holds the pending control messages and the creation\n" +
			"times of groups. SQLite reads a page only when a statement needs it, so\n" +
			"damage can go unnoticed until then. The article store, articles.pebble,\n" +
			"is not checked.\n\n" +
			"The check reads the whole file while the daemon runs, so it takes about as\n" +
			"long as reading the file from disk. Damage is reported with up to ten of\n" +
			"the problems SQLite found, and fails the metadata store: admission stops\n" +
			"until a restart, and the start refuses the damaged file unless\n" +
			"metadata.check-at-start is false. Restore the file from a backup.",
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
			"capacity without deferring articles.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "storage.sync"})
		},
	})
	return storage
}

func expiryCommand(site *string) *cobra.Command {
	return &cobra.Command{
		Use:   "expire",
		Short: "Clear expired articles, history, and delivery work",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "operator.expire"})
		},
	}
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

func (s *daemon) syncStorage(ctx context.Context) (string, error) {
	if err := s.storage.Sync(ctx); err != nil {
		return "", err
	}
	return "synced storage configuration\n", nil
}

// checkMetadata runs the metadata database's integrity check for gonn
// storage check. Damage fails the metadata store, as a write that hit it
// would: admission stops until a restart, and the operator restores the
// file.
func (s *daemon) checkMetadata(ctx context.Context) (string, error) {
	started := time.Now()
	err := s.controls.QuickCheck(ctx)
	if errors.Is(err, metadata.ErrDamaged) {
		s.state.StoreFailed(admissionstate.MetadataStore, err)
		return "", fmt.Errorf("%w; admission stopped until a restart", err)
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("metadata database ok, checked in %s\n", time.Since(started).Round(time.Millisecond)), nil
}
