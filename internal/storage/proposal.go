package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/sitefile"
)

// AddBuffer stages a cycbuff as the last member of a metabuf in the
// proposal; sync moves it to the metabuf's write point. Without a
// named metabuf, the cycbuff joins the metabuf of its own name, which is
// staged too if it does not exist. That keeps the one-step workflow of a
// buffer and a same-named destination, and re-adding a removed member puts
// it back into its metabuf.
func (m *Manager) AddBuffer(args []string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(args) == 2 {
		args = append(args, "")
	}
	if len(args) != 3 || !validName(args[0]) || args[0] == "trash" {
		return "", errors.New("expected a valid buffer name and capacity")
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
	if slices.ContainsFunc(cfg.Buffers, func(b BufferSettings) bool { return b.Name == name }) {
		return "", fmt.Errorf("buffer %q is already configured", name)
	}
	target := args[2]
	if target == "" {
		target = name
		if MetabufIndex(cfg.Metabufs, target) < 0 {
			cfg.Metabufs = append(cfg.Metabufs, MetabufSettings{Name: target})
		}
	}
	index := MetabufIndex(cfg.Metabufs, target)
	if index < 0 {
		return "", fmt.Errorf("unknown metabuf %q; stage it with storage metabuf add", target)
	}
	size := sitefile.FormatCapacity(capacity)
	cfg.Buffers = append(cfg.Buffers, BufferSettings{Name: name, Size: size})
	cfg.Metabufs[index].Members = append(cfg.Metabufs[index].Members, name)
	if err := m.saveDraft(cfg); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\t%s\tmember of metabuf %s\tawaiting sync\n", name, size, target), nil
}

// AddMetabuf stages an empty metabuf in the proposal.
func (m *Manager) AddMetabuf(args []string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(args) != 1 || !validName(args[0]) || args[0] == "trash" {
		return "", errors.New("expected a valid metabuf name")
	}
	cfg, err := m.editDraft()
	if err != nil {
		return "", err
	}
	name := args[0]
	if MetabufIndex(cfg.Metabufs, name) >= 0 {
		return "", fmt.Errorf("metabuf %q is already configured", name)
	}
	cfg.Metabufs = append(cfg.Metabufs, MetabufSettings{Name: name, Members: []string{}})
	if err := m.saveDraft(cfg); err != nil {
		return "", err
	}
	return name + "\tawaiting sync\n", nil
}

// RemoveMetabuf stages the removal of a metabuf. Members and rules would
// lose their metabuf, so the operator removes or redirects them first.
func (m *Manager) RemoveMetabuf(args []string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(args) != 1 {
		return "", errors.New("expected a metabuf name")
	}
	cfg, err := m.editDraft()
	if err != nil {
		return "", err
	}
	name := args[0]
	index := MetabufIndex(cfg.Metabufs, name)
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

// SetRule stages a storage rule: a new one goes before the final
// catch-all, or before the named rule.
func (m *Manager) SetRule(args []string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(args) != 4 || !validName(args[0]) {
		return "", errors.New("expected a valid rule name, group patterns, and destination")
	}
	name, pattern, destination, before := args[0], args[1], args[2], args[3]
	if strings.ContainsFunc(pattern, unicode.IsControl) {
		return "", errors.New("group patterns are one line") // rule list has a line for each rule.
	}
	if _, err := groups.Compile(pattern); err != nil {
		return "", err
	}
	cfg, err := m.editDraft()
	if err != nil {
		return "", err
	}
	if destination != "trash" {
		index := MetabufIndex(cfg.Metabufs, destination)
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

	rule := RuleSettings{Name: name, Groups: pattern, Destination: destination}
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

// RemoveRule stages the removal of a storage rule.
func (m *Manager) RemoveRule(args []string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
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

// editDraft requires mu. It refuses if storage.yaml has changes that are not
// loaded: a new proposal starts without them, and its sync would undo them.
func (m *Manager) editDraft() (Configuration, error) {
	if m.syncing {
		return Configuration{}, errSyncing
	}
	if err := m.checkRulesLoaded(); err != nil {
		return Configuration{}, err
	}
	return m.draft()
}

func ruleIndex(rules []RuleSettings, name string) int {
	return slices.IndexFunc(rules, func(rule RuleSettings) bool { return rule.Name == name })
}

// Sync preallocates the buffers the proposal adds and activates the
// proposal. Filing continues in the running configuration while the
// buffers are allocated. Storage changes are refused meanwhile.
//
// shown is SyncPlan.Shown of the plan that somebody has seen, or empty. room
// refuses new buffers that do not fit on the disk. If Sync fails, storage is
// as before, and the changes stay staged, unless the error matches
// sitefile.ErrNotSynced: then they are in effect.
func (m *Manager) Sync(ctx context.Context, shown string, room func(int64) error) error {
	return m.change(ctx, func() (next, draft Configuration, err error) {
		draft, err = m.editDraft()
		if err == nil {
			err = m.checkShown(shown)
		}
		if err == nil {
			err = m.checkSync(draft, m.Active(), room)
		}
		return draft, draft, err
	})
}

var errSyncing = errors.New("storage sync is in progress")

// change allocates the buffers that next adds and activates next. plan gives
// next and the proposal as it is, which must still be the same after the
// allocation. It is called with mu held, and refuses a change during another.
func (m *Manager) change(ctx context.Context, plan func() (next, draft Configuration, err error)) error {
	m.mu.Lock()
	cfg, draft, err := plan()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	current := m.Active()
	m.syncing = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.syncing = false
		m.mu.Unlock()
	}()

	// Keep the running snapshot available to transit while preallocating.
	prepared, err := m.prepare(ctx, cfg, current)
	if err != nil {
		return err
	}
	unsynced, err := m.publish(ctx, prepared, draft)
	if err != nil {
		return errors.Join(err, prepared.discard())
	}
	if unsynced != nil {
		// The new buffers keep their second names until the next start. If a power failure
		// brings the old storage.yaml back, a sync knows them by those and takes them.
		return notConfirmed("the new storage is in use", unsynced)
	}
	for _, allocation := range prepared.additions {
		removePublishedBufferLink(allocation.final)
	}
	return nil
}

// publish activates the prepared configuration, unless the proposal is no
// longer the planned one. A member added to a
// metabuf goes in directly after the metabuf's current member and becomes
// current at once, so filing continues in the new capacity. The metabuf's
// turn lock is held from choosing that place until the switch is recorded.
// The recorded state of each metabuf the sync removes is dropped before the
// configuration is published: such a metabuf has no members, so losing its
// state to a failed publish costs nothing. The errors are those of saveRules:
// after an err nothing uses the new buffers, and with unsynced they are in use.
func (m *Manager) publish(ctx context.Context, prepared *preparedStorage, planned Configuration) (unsynced, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	draft, err := m.draft()
	if err != nil {
		return nil, err
	}
	if !equalConfigurations(draft, planned) {
		return nil, errors.New("storage proposal changed during sync")
	}
	if err := m.checkRulesLoaded(); err != nil {
		return nil, err
	}
	activation, err := m.rotation.placeAdded(ctx, m.Active(), &prepared.next)
	if err != nil {
		return nil, err
	}
	if err := m.forgetRemovedMetabufs(ctx, m.Active(), prepared.next); err != nil {
		activation.cancel()
		return nil, err
	}
	unsynced, err = m.saveRules(prepared.next.Config)
	if err != nil {
		activation.cancel()
		return nil, err
	}
	m.activate(prepared.next)
	activation.activate(ctx, prepared.next)
	if err := os.Remove(sitefile.Path(m.site, draftFilename)); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("remove published storage draft", "error", err)
	}
	return unsynced, nil
}

// forgetRemovedMetabufs drops the recorded state of every metabuf that
// running has and next does not.
func (m *Manager) forgetRemovedMetabufs(ctx context.Context, running, next Snapshot) error {
	for _, metabuf := range running.Config.Metabufs {
		if MetabufIndex(next.Config.Metabufs, metabuf.Name) < 0 {
			if err := m.rotation.forget(ctx, metabuf.Name); err != nil {
				return fmt.Errorf("forget removed metabuf %q: %w", metabuf.Name, err)
			}
		}
	}
	return nil
}
