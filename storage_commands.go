package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"gonn/internal/groups"
)

func storageCommand(site *string) *cobra.Command {
	storage := &cobra.Command{Use: "storage", Short: "Configure article storage"}
	buffer := &cobra.Command{Use: "buffer", Short: "Configure cyclic article buffers"}
	rule := &cobra.Command{Use: "rule", Short: "Configure first-match storage rules"}

	var capacity string
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Stage a new cycbuff",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, controlRequest{Action: "storage.buffer.add", Args: []string{args[0], capacity}})
		},
	}
	add.Flags().StringVar(&capacity, "size", "", "preallocated capacity in KiB, MiB, or GiB")
	_ = add.MarkFlagRequired("size")
	buffer.AddCommand(add,
		bufferLifecycleCommand(site, "list", "List cycbuffs or their retained articles", cobra.MaximumNArgs(1)),
		bufferLifecycleCommand(site, "retire", "Close a cycbuff to new writes", cobra.ExactArgs(1)),
		bufferLifecycleCommand(site, "drain", "Expire all articles in a cycbuff and clear their references", cobra.ExactArgs(1)),
		bufferLifecycleCommand(site, "remove", "Remove an empty retired cycbuff", cobra.ExactArgs(1)),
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
	storage.AddCommand(buffer, rule, &cobra.Command{
		Use:   "sync",
		Short: "Preallocate new buffers and activate the proposed configuration",
		Args:  cobra.NoArgs,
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

func (m *storageManager) addBuffer(args []string) (string, error) {
	if len(args) != 2 || !validStorageName(args[0]) || args[0] == "trash" {
		return "", errors.New("expected a valid cycbuff name and capacity")
	}
	capacity, err := parseBufferCapacity(args[1])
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
	size := formatBufferCapacity(capacity)
	cfg.Buffers = append(cfg.Buffers, storageBufferSettings{Name: name, Size: size})
	if err := m.saveDraft(cfg); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\t%s\tawaiting sync\n", name, size), nil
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

func (s *controlServer) syncStorage() (string, error) {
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
	if err := s.publishStorage(prepared); err != nil {
		return "", errors.Join(err, prepared.discard())
	}
	for _, allocation := range prepared.additions {
		removePublishedBufferLink(allocation.final)
	}
	return "synced storage configuration\n", nil
}

func (s *controlServer) publishStorage(prepared *preparedStorage) error {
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
	if err := replaceYAML(sitePath(s.site, storageRulesFilename), draft); err != nil {
		return err
	}
	manager.active = prepared.next
	if err := os.Remove(sitePath(s.site, storageDraftFilename)); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("remove published storage draft", "error", err)
	}
	return nil
}
