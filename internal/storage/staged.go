package storage

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"strings"
	"syscall"

	"github.com/isotopp/gonn/internal/sitefile"
)

// SyncPlan says what Sync would do now.
type SyncPlan struct {
	// Shown stands for the storage and what is staged. Whoever has looked at the plan
	// gives it to Sync or Discard, which then refuse if either is another by then.
	Shown string `json:"shown"`
	// Rules is nil if the staged changes cannot be read. Refusal then says why.
	Rules *RuleList `json:"rules"`
	// Makes are the buffers that a sync makes, and Bytes what they take from the disk
	// beside what a sync that was cut short has taken for them already.
	Makes []PlannedBuffer `json:"makes"`
	Bytes int64           `json:"bytes"`
	// MakesMetabufs and DeletesMetabufs have no articles: a metabuf is made empty, and
	// goes only without buffers. No sync deletes a buffer.
	MakesMetabufs   []string `json:"makes_metabufs"`
	DeletesMetabufs []string `json:"deletes_metabufs"`
	// Refusal is why Sync would refuse, or empty.
	Refusal string `json:"refusal,omitempty"`
}

// PlannedBuffer is a buffer that a sync makes.
type PlannedBuffer struct {
	Name    string `json:"name"`
	Metabuf string `json:"metabuf"`
	Bytes   int64  `json:"bytes"`
}

// PlanSync returns what Sync would do, and changes nothing. room refuses new buffers
// that do not fit on the disk. An error means that gonn cannot say it.
func (m *Manager) PlanSync(room func(int64) error) (SyncPlan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	plan := SyncPlan{Makes: []PlannedBuffer{}, MakesMetabufs: []string{}, DeletesMetabufs: []string{}}
	var err error
	if plan.Shown, err = m.shown(); err != nil {
		return SyncPlan{}, err
	}
	draft, err := m.draft()
	if _, unreadable := errors.AsType[*Fault](err); unreadable {
		plan.Refusal = wordsOf(err)
		return plan, nil
	} else if err != nil {
		return SyncPlan{}, err
	}
	active := m.Active()
	rules := listRules(active.Config, draft)
	plan.Rules = &rules
	for _, buffer := range draft.Buffers {
		if _, there := active.Buffers[buffer.Name]; there {
			continue
		}
		if size, err := sitefile.ParseCapacity(buffer.Size); err == nil {
			plan.Makes = append(plan.Makes, PlannedBuffer{Name: buffer.Name, Metabuf: Snapshot{Config: draft}.metabufOf(buffer.Name), Bytes: size})
		}
	}
	for _, metabuf := range draft.Metabufs {
		if MetabufIndex(active.Config.Metabufs, metabuf.Name) < 0 {
			plan.MakesMetabufs = append(plan.MakesMetabufs, metabuf.Name)
		}
	}
	for _, metabuf := range active.Config.Metabufs {
		if MetabufIndex(draft.Metabufs, metabuf.Name) < 0 {
			plan.DeletesMetabufs = append(plan.DeletesMetabufs, metabuf.Name)
		}
	}
	plan.Bytes = m.spaceFor(draft, active)
	if _, err := m.editDraft(); err != nil {
		plan.Refusal = wordsOf(err)
	} else if err := m.checkSync(draft, active, room); err != nil {
		plan.Refusal = wordsOf(err)
	}
	return plan, nil
}

// checkSync requires mu. It refuses a proposal that cannot take effect, or whose new
// buffers do not fit.
func (m *Manager) checkSync(draft Configuration, active Snapshot, room func(int64) error) error {
	if _, err := checkProposal(draft, active); err != nil {
		return err
	}
	if need := m.spaceFor(draft, active); need > 0 {
		return room(need)
	}
	return nil
}

// spaceFor returns how many bytes the buffers that next adds take from the disk. What an
// interrupted sync has allocated is used again, so it is taken already.
func (m *Manager) spaceFor(next Configuration, active Snapshot) int64 {
	var need int64
	for _, buffer := range next.Buffers {
		size, err := sitefile.ParseCapacity(buffer.Size)
		if _, there := active.Buffers[buffer.Name]; there || err != nil {
			continue
		}
		size -= min(size, allocated(stagedBufferPath(m.bufferPath(buffer.Name))))
		if need > math.MaxInt64-size {
			return math.MaxInt64
		}
		need += size
	}
	return need
}

// allocated returns how much of the disk the file at path takes, or 0 if there is none.
func allocated(path string) int64 {
	info, err := existingRegularFile(path)
	if err != nil || info == nil {
		return 0
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return stat.Blocks * 512
	}
	return 0
}

// Discard drops the staged changes, and what an interrupted sync has allocated for them.
// It works with a proposal that cannot be read too. shown is SyncPlan.Shown of the plan
// that somebody has seen, or empty.
func (m *Manager) Discard(shown string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.syncing {
		return "", errSyncing
	}
	if err := m.checkShown(shown); err != nil {
		return "", err
	}
	err := os.Remove(sitefile.Path(m.site, draftFilename))
	if errors.Is(err, fs.ErrNotExist) {
		return "nothing is staged\n", m.dropAllocations()
	}
	if err != nil {
		return "", err
	}
	if err := m.dropAllocations(); err != nil {
		return "", &Fault{"the staged changes are dropped, but what was made on the disk for them could not be deleted", err}
	}
	return "dropped the staged changes\n", nil
}

const pendingSuffix = ".cycbuff.pending"

// dropAllocations requires mu, and that no sync is in progress. It deletes the files of
// buffers that a sync began to make and did not put to use, since gonn was killed.
func (m *Manager) dropAllocations() error {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, entry := range entries {
		name, found := strings.CutSuffix(strings.TrimPrefix(entry.Name(), "."), pendingSuffix)
		path := m.bufferPath(name)
		if !found || !validName(name) || entry.Name() != "."+name+pendingSuffix || !entry.Type().IsRegular() {
			continue
		}
		if m.Active().Buffers[name] != nil {
			removePublishedBufferLink(path)
			continue
		}
		staged, err := existingRegularFile(stagedBufferPath(path))
		if err != nil || staged == nil {
			errs = append(errs, err)
			continue
		}
		// The sync may have given it its final name already.
		if final, err := existingRegularFile(path); err == nil && final != nil && os.SameFile(final, staged) {
			errs = append(errs, os.Remove(path))
		}
		errs = append(errs, os.Remove(stagedBufferPath(path)))
	}
	return errors.Join(errs...)
}

// shown requires mu. It returns a hash of the storage in effect and of the file with the
// staged changes, whatever is in that.
func (m *Manager) shown() (string, error) {
	draft, err := os.ReadFile(sitefile.Path(m.site, draftFilename))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	text, err := json.Marshal([]any{m.Active().Config, draft})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(text)
	return base64.RawURLEncoding.EncodeToString(sum[:16]), nil
}

// checkShown requires mu.
func (m *Manager) checkShown(shown string) error {
	if shown == "" {
		return nil
	}
	now, err := m.shown()
	if err == nil && now != shown {
		err = errors.New("the storage or what is staged was changed meanwhile, so nothing was done; look at it again")
	}
	return err
}
