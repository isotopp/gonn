package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"gonn/internal/groups"
	"gonn/internal/sitefile"
)

func storageCommand(site *string) *cobra.Command {
	storage := &cobra.Command{Use: "storage", Short: "Configure article storage"}
	buffer := &cobra.Command{Use: "buffer", Short: "Configure cyclic article buffers"}
	metabuf := &cobra.Command{Use: "metabuf", Short: "Configure metabufs, the ordered groups of cycbuffs that rules name"}
	rule := &cobra.Command{Use: "rule", Short: "Configure first-match storage rules"}

	var capacity, member string
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Stage a new cycbuff as a member of a metabuf",
		Long: "Stage a new cycbuff as a member of a metabuf.\n\n" +
			"With --metabuf, the metabuf must exist in the proposed configuration.\n" +
			"Without it, the cycbuff joins the metabuf of its own name, which is\n" +
			"staged as well if it does not exist yet.\n\n" +
			"On storage sync, a new member of a metabuf that is in use goes\n" +
			"directly after the metabuf's current member and becomes current at\n" +
			"once. Filing continues during the sync, and no retained article is\n" +
			"overwritten until the new member has been filled once.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, controlRequest{Action: "storage.buffer.add", Args: []string{args[0], capacity, member}})
		},
	}
	add.Flags().StringVar(&capacity, "size", "", "preallocated capacity in KiB, MiB, or GiB")
	add.Flags().StringVar(&member, "metabuf", "", "metabuf to add the cycbuff to (default: the metabuf of the same name)")
	_ = add.MarkFlagRequired("size")
	buffer.AddCommand(add,
		bufferLifecycleCommand(site, "list", "List cycbuffs grouped by metabuf, or the retained articles of one cycbuff", cobra.MaximumNArgs(1)),
		withLongHelp(bufferLifecycleCommand(site, "retire", "Close a cycbuff to new writes", cobra.ExactArgs(1)),
			"Close a cycbuff to new writes and take it out of its metabuf's rotation,\n"+
				"without changing the rules that name the metabuf. Its articles stay\n"+
				"readable until the rest of the ring overwrites newer articles: the\n"+
				"wrap sweep and expiry then clear every article filed before the\n"+
				"metabuf's ring horizon, or past the posting cutoff, whichever comes\n"+
				"first. When it is the current member, the next active member becomes\n"+
				"current at once, and articles being filed go there. Retiring the last\n"+
				"active member of a metabuf is refused while a rule names the metabuf."),
		bufferLifecycleCommand(site, "drain", "Expire all articles in a cycbuff and clear their references", cobra.ExactArgs(1)),
		bufferRemoveCommand(site),
		&cobra.Command{
			Use:   "cleanup",
			Short: "Remove every retired cycbuff that is ready for removal",
			Long: "Remove every retired cycbuff that is ready for removal, that is, one\n" +
				"that no article references any more. Each removal is reported, and so\n" +
				"is each retired cycbuff left in place, with the reason.",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "storage.buffer.cleanup"})
			},
		},
	)

	metabuf.AddCommand(
		&cobra.Command{
			Use:   "add <name>",
			Short: "Stage an empty metabuf",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "storage.metabuf.add", Args: args})
			},
		},
		&cobra.Command{
			Use:   "remove <name>",
			Short: "Stage the removal of a metabuf without members or rules",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "storage.metabuf.remove", Args: args})
			},
		},
	)

	var patterns, destination, before string
	set := &cobra.Command{
		Use:   "set <name>",
		Short: "Stage a storage rule",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := controlRequest{Action: "storage.rule.set", Args: []string{args[0], patterns, destination, before}}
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
				return runControlCommand(cmd, *site, controlRequest{Action: "storage.rule.list"})
			},
		},
		&cobra.Command{
			Use:   "remove <name>",
			Short: "Stage the removal of a rule",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "storage.rule.remove", Args: args})
			},
		},
	)
	storage.AddCommand(buffer, metabuf, rule, &cobra.Command{
		Use:   "sync",
		Short: "Preallocate new buffers and activate the proposed configuration",
		Long: "Preallocate new buffers and activate the proposed configuration.\n\n" +
			"A new member of a metabuf goes directly after the metabuf's current\n" +
			"member and becomes current at once, so filing continues in the new\n" +
			"capacity without deferring articles.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, controlRequest{Action: "storage.sync"})
		},
	})
	return storage
}

func bufferLifecycleCommand(site *string, action, description string, validate cobra.PositionalArgs) *cobra.Command {
	usage := action + " <name>"
	if action == "list" {
		usage = "list [<name>]"
	}
	return &cobra.Command{
		Use:   usage,
		Short: description,
		Args:  validate,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, controlRequest{Action: "storage.buffer." + action, Args: args})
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
		Short: "Remove an empty retired cycbuff",
		Long: "Remove a retired cycbuff that is ready for removal, that is, one that no\n" +
			"article references any more. The removal takes effect at once.\n\n" +
			"With --automatic, a retired cycbuff that is not ready yet is marked for\n" +
			"automatic removal instead. The mark is kept in storage.yaml, and gonn\n" +
			"removes the cycbuff after the wrap sweep, expiry run, or drain that\n" +
			"clears its last article reference.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			action := "storage.buffer.remove"
			if automatic {
				action = "storage.buffer.autoremove"
			}
			return runControlCommand(cmd, *site, controlRequest{Action: action, Args: args})
		},
	}
	remove.Flags().BoolVar(&automatic, "automatic", false, "if the cycbuff still holds articles, remove it once it is empty")
	return remove
}

// addBuffer stages a cycbuff as the last member of a metabuf in the
// proposal; sync moves it to the metabuf's write point. Without a
// named metabuf, the cycbuff joins the metabuf of its own name, which is
// staged too if it does not exist. That keeps the one-step workflow of a
// buffer and a same-named destination, and re-adding a removed member puts
// it back into its metabuf.
func (m *storageManager) addBuffer(args []string) (string, error) {
	if len(args) == 2 {
		args = append(args, "")
	}
	if len(args) != 3 || !validStorageName(args[0]) || args[0] == "trash" {
		return "", errors.New("expected a valid cycbuff name and capacity")
	}
	capacity, err := sitefile.ParseCapacity(args[1])
	if err != nil {
		return "", err
	}
	cfg, err := m.editDraft()
	if err != nil {
		return "", err
	}
	name := args[0]
	if slices.ContainsFunc(cfg.Buffers, func(b storageBufferSettings) bool { return b.Name == name }) {
		return "", fmt.Errorf("cycbuff %q is already configured", name)
	}
	target := args[2]
	if target == "" {
		target = name
		if metabufIndex(cfg.Metabufs, target) < 0 {
			cfg.Metabufs = append(cfg.Metabufs, storageMetabufSettings{Name: target})
		}
	}
	index := metabufIndex(cfg.Metabufs, target)
	if index < 0 {
		return "", fmt.Errorf("unknown metabuf %q; stage it with storage metabuf add", target)
	}
	size := sitefile.FormatCapacity(capacity)
	cfg.Buffers = append(cfg.Buffers, storageBufferSettings{Name: name, Size: size})
	cfg.Metabufs[index].Members = append(cfg.Metabufs[index].Members, name)
	if err := m.saveDraft(cfg); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\t%s\tmember of metabuf %s\tawaiting sync\n", name, size, target), nil
}

func (m *storageManager) addMetabuf(args []string) (string, error) {
	if len(args) != 1 || !validStorageName(args[0]) || args[0] == "trash" {
		return "", errors.New("expected a valid metabuf name")
	}
	cfg, err := m.editDraft()
	if err != nil {
		return "", err
	}
	name := args[0]
	if metabufIndex(cfg.Metabufs, name) >= 0 {
		return "", fmt.Errorf("metabuf %q is already configured", name)
	}
	cfg.Metabufs = append(cfg.Metabufs, storageMetabufSettings{Name: name, Members: []string{}})
	if err := m.saveDraft(cfg); err != nil {
		return "", err
	}
	return name + "\tawaiting sync\n", nil
}

// removeMetabuf stages the removal of a metabuf. Members and rules would
// lose their metabuf, so the operator removes or redirects them first.
func (m *storageManager) removeMetabuf(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a metabuf name")
	}
	cfg, err := m.editDraft()
	if err != nil {
		return "", err
	}
	name := args[0]
	index := metabufIndex(cfg.Metabufs, name)
	if index < 0 {
		return "", fmt.Errorf("unknown metabuf %q", name)
	}
	if members := cfg.Metabufs[index].Members; len(members) > 0 {
		return "", fmt.Errorf("metabuf %q still has members %s; remove them first", name, strings.Join(members, ", "))
	}
	for _, rule := range cfg.Rules {
		if rule.Destination == name {
			return "", fmt.Errorf("storage rule %q names metabuf %q; redirect or remove it first", rule.Name, name)
		}
	}
	cfg.Metabufs = slices.Delete(cfg.Metabufs, index, index+1)
	if err := m.saveDraft(cfg); err != nil {
		return "", err
	}
	return name + "\tremoval awaiting sync\n", nil
}

func (m *storageManager) setRule(args []string) (string, error) {
	if len(args) != 4 || !validStorageName(args[0]) {
		return "", errors.New("expected a valid rule name, group patterns, and destination")
	}
	name, pattern, destination, before := args[0], args[1], args[2], args[3]
	if _, err := groups.Compile(pattern); err != nil {
		return "", err
	}
	cfg, err := m.editDraft()
	if err != nil {
		return "", err
	}
	if destination != "trash" {
		index := metabufIndex(cfg.Metabufs, destination)
		if index < 0 {
			return "", fmt.Errorf("unknown metabuf %q", destination)
		}
		active := func(member string) bool {
			buffer := bufferIndex(cfg.Buffers, member)
			return buffer >= 0 && !cfg.Buffers[buffer].Retired
		}
		if !slices.ContainsFunc(cfg.Metabufs[index].Members, active) {
			return "", fmt.Errorf("metabuf %q has no active member", destination)
		}
	}

	rule := storageRuleSettings{Name: name, Groups: pattern, Destination: destination}
	oldIndex := ruleIndex(cfg.Rules, name)
	if oldIndex >= 0 && (before == "" || before == name) {
		cfg.Rules[oldIndex] = rule
	} else {
		if oldIndex >= 0 {
			cfg.Rules = slices.Delete(cfg.Rules, oldIndex, oldIndex+1)
		}
		at := len(cfg.Rules)
		if before != "" {
			at = ruleIndex(cfg.Rules, before)
			if at < 0 {
				return "", fmt.Errorf("unknown rule %q", before)
			}
		} else if at > 0 && strings.TrimSpace(cfg.Rules[at-1].Groups) == "*" {
			at--
		}
		cfg.Rules = slices.Insert(cfg.Rules, at, rule)
	}
	if err := m.saveDraft(cfg); err != nil {
		return "", err
	}
	return name + "\tawaiting sync\n", nil
}

func (m *storageManager) removeRule(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a rule name")
	}
	cfg, err := m.editDraft()
	if err != nil {
		return "", err
	}
	index := ruleIndex(cfg.Rules, args[0])
	if index < 0 {
		return "", fmt.Errorf("unknown rule %q", args[0])
	}
	cfg.Rules = slices.Delete(cfg.Rules, index, index+1)
	if err := m.saveDraft(cfg); err != nil {
		return "", err
	}
	return args[0] + "\tawaiting sync\n", nil
}

func (m *storageManager) editDraft() (storageConfiguration, error) {
	if m.syncing {
		return storageConfiguration{}, errors.New("storage sync is in progress")
	}
	return m.draft()
}

func ruleIndex(rules []storageRuleSettings, name string) int {
	return slices.IndexFunc(rules, func(rule storageRuleSettings) bool { return rule.Name == name })
}

func (m *storageManager) listRules() (string, error) {
	proposed, err := m.draft()
	if err != nil {
		return "", err
	}
	var out strings.Builder
	write := func(heading string, rules []storageRuleSettings) {
		fmt.Fprintln(&out, heading)
		for _, rule := range rules {
			fmt.Fprintf(&out, "%s\t%s\t%s\n", rule.Name, rule.Groups, rule.Destination)
		}
	}
	write("active", m.active.config.Rules)
	if !equalStorageConfigurations(m.active.config, proposed) {
		write("proposed (awaiting sync)", proposed.Rules)
	}
	return out.String(), nil
}

func (s *controlServer) syncStorage(ctx context.Context) (string, error) {
	s.mu.Lock()
	manager := s.storage
	cfg, err := manager.editDraft()
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	current := manager.active
	manager.syncing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		manager.syncing = false
		s.mu.Unlock()
	}()

	// Keep the running snapshot available to transit while preallocating.
	prepared, err := manager.prepare(cfg, current)
	if err != nil {
		return "", err
	}
	if err := s.publishStorage(ctx, prepared); err != nil {
		return "", errors.Join(err, prepared.discard())
	}
	for _, allocation := range prepared.additions {
		removePublishedBufferLink(allocation.final)
	}
	return "synced storage configuration\n", nil
}

// publishStorage activates the prepared configuration. A member added to a
// metabuf goes in directly after the metabuf's current member and becomes
// current at once, so filing continues in the new capacity. The metabuf's
// turn lock is held from choosing that place until the switch is recorded.
// The recorded state of each metabuf the sync removes is dropped before the
// configuration is published: such a metabuf has no members, so losing its
// state to a failed publish costs nothing.
func (s *controlServer) publishStorage(ctx context.Context, prepared *preparedStorage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	manager := s.storage
	draft, err := manager.draft()
	if err != nil {
		return err
	}
	if !equalStorageConfigurations(draft, prepared.next.config) {
		return errors.New("storage proposal changed during sync")
	}
	activation, err := s.admission.rotation.placeAdded(ctx, manager.active, &prepared.next)
	if err != nil {
		return err
	}
	if err := s.forgetRemovedMetabufs(ctx, manager.active, prepared.next); err != nil {
		activation.cancel()
		return err
	}
	if err := sitefile.ReplaceYAML(sitefile.Path(s.site, storageRulesFilename), prepared.next.config); err != nil {
		activation.cancel()
		return err
	}
	manager.active = prepared.next
	activation.activate(ctx, prepared.next)
	if err := os.Remove(sitefile.Path(s.site, storageDraftFilename)); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("remove published storage draft", "error", err)
	}
	return nil
}

// forgetRemovedMetabufs drops the recorded state of every metabuf that
// running has and next does not.
func (s *controlServer) forgetRemovedMetabufs(ctx context.Context, running, next activeStorage) error {
	for _, metabuf := range running.config.Metabufs {
		if metabufIndex(next.config.Metabufs, metabuf.Name) < 0 {
			if err := s.admission.rotation.forget(ctx, metabuf.Name); err != nil {
				return fmt.Errorf("forget removed metabuf %q: %w", metabuf.Name, err)
			}
		}
	}
	return nil
}
