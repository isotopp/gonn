package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/gate"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spool"
)

// Snapshot is the published storage state: the active configuration, its
// compiled rules, and the open buffers by name. A snapshot never changes
// once published; callers must not change its configuration or maps.
type Snapshot struct {
	Config  Configuration
	Rules   []groups.StorageRule
	Buffers map[string]*Buffer
	// generation counts the syncs that published this snapshot's
	// membership. A filing whose snapshot is older than the turn of its
	// metabuf retries with a newer one.
	generation uint64
}

// Buffer is an open cycbuff with its gate. A filing is inside the gate from
// before its spool append until its metadata is filed, and many can be at once.
// A drain, a retirement or a removal shuts the gate.
//
// On a full disk a filing can stay inside until there is space. So nobody may
// wait for the gate with a lock that others need: filings wait for it without
// their turn lock, and drain and retire without the Manager's lock. Everybody
// else only tries.
type Buffer struct {
	*spool.Buffer
	filings gate.Gate
	// retired is written with the Manager's lock held and the gate shut, and
	// read with either of them or from inside the gate.
	retired bool
	// reading is held shared while expiry and the statistics look at records,
	// so that a removal does not close the file meanwhile. Nothing waits for
	// the article store under it.
	reading sync.RWMutex
}

// beginWrite enters the gate for a filing. If the gate is shut, release is nil,
// and opened is closed when it opens.
func (b *Buffer) beginWrite() (release func(), opened <-chan struct{}, err error) {
	leave, opened := b.filings.TryEnter()
	if leave == nil {
		return nil, opened, nil
	}
	if b.retired {
		leave()
		return nil, nil, ErrMemberRetired
	}
	return sync.OnceFunc(leave), nil, nil
}

// Manager owns the site's article storage. Its lock is held while storage
// changes, and guards the sync in progress.
type Manager struct {
	site, dir string
	options   spool.Options
	history   ArticleStore
	rotation  *metabufRotation
	// active is the published snapshot. It is replaced under mu, and read
	// without: whoever files or reads articles never waits for a storage
	// change.
	active  atomic.Pointer[Snapshot]
	mu      sync.Mutex
	syncing bool // Under mu.
	// unloadedWarned says, under mu, that the log has a line about an automatic
	// removal that waits until the changes to storage.yaml are loaded.
	unloadedWarned bool
	// expiry is held while daily expiry runs (BeginExpiry) and during a
	// wrap sweep pass, which skips its turn when expiry holds it.
	expiry sync.Mutex
	counts referenceCounts
	// removed is what OnRemoval was given, or nil.
	removed func(buffer string)
}

// OnRemoval makes the Manager call do for each buffer that RemoveMarkedBuffers removes. It
// runs under the Manager's lock, so it must not wait. Call OnRemoval before anything else
// uses the Manager.
func (m *Manager) OnRemoval(do func(buffer string)) { m.removed = do }

// Open opens the storage of the site in siteDir: it reads storage.yaml,
// finishes or undoes interrupted buffer removals, and opens each cycbuff
// in dir. history is the site's article store, which the daemon opens and
// closes; storage keeps the metabuf turns and ring horizons there.
func Open(siteDir, dir string, options spool.Options, history ArticleStore) (*Manager, error) {
	manager := &Manager{site: siteDir, dir: dir, options: options, history: history, rotation: newMetabufRotation(history)}
	cfg, err := manager.readActive()
	if err != nil {
		return nil, err
	}
	layout, err := compile(cfg)
	if err != nil {
		return nil, err
	}
	definitions := layout.buffers
	if err := manager.recoverBufferRemovals(definitions); err != nil {
		return nil, err
	}
	active := Snapshot{Config: cfg, Rules: layout.rules, Buffers: make(map[string]*Buffer, len(definitions))}
	manager.activate(active)
	for _, entry := range cfg.Buffers {
		definition := definitions[entry.Name]
		buffer, err := openBuffer(manager.bufferPath(entry.Name), definition.size, options)
		if err != nil {
			_ = manager.Close()
			return nil, err
		}
		active.Buffers[entry.Name] = &Buffer{Buffer: buffer, retired: definition.retired}
		removePublishedBufferLink(manager.bufferPath(entry.Name))
	}
	return manager, nil
}

// Fixed returns a manager that serves already opened buffers under cfg,
// with history as its article store but without a site directory. A
// buffer is retired when cfg says so. It cannot sync or change buffers;
// daemon tests use it to run commands and expiry over spools they built
// by hand.
func Fixed(cfg Configuration, buffers map[string]*spool.Buffer, history ArticleStore) *Manager {
	active := Snapshot{Config: cfg, Buffers: make(map[string]*Buffer, len(buffers))}
	for name, buffer := range buffers {
		index := bufferIndex(cfg.Buffers, name)
		active.Buffers[name] = &Buffer{Buffer: buffer, retired: index >= 0 && cfg.Buffers[index].Retired}
	}
	manager := &Manager{history: history}
	manager.activate(active)
	return manager
}

// Active returns the published snapshot. It never waits.
func (m *Manager) Active() Snapshot { return *m.active.Load() }

// activate publishes next. Once others use the Manager, it requires mu.
func (m *Manager) activate(next Snapshot) { m.active.Store(&next) }

// ReadArticle returns the article a token names from whichever active
// cycbuff holds it, or nil when none does (the token was overwritten or its
// cycbuff removed). The outbound delivery and the reader sessions read
// articles through it.
func (m *Manager) ReadArticle(token spool.Token) ([]byte, error) {
	buffers := m.Active().Buffers
	for _, buffer := range buffers {
		raw, err := buffer.Read(token)
		if !errors.Is(err, spool.ErrUnavailable) {
			return raw, err
		}
	}
	return nil, nil
}

// Fits reports whether an active member of the metabuf can hold an article
// of length bytes, if not on the current turn, then on its own.
func (s Snapshot) Fits(metabuf string, length int) bool {
	return slices.ContainsFunc(s.activeMembers(metabuf), func(member string) bool { return s.Buffers[member].Fits(length) })
}

// Overwritten reports whether the token's buffer has written over its
// record, or is gone. It does not touch the disk, so it suits long lists.
// ReadArticle also finds a damaged record.
func (s Snapshot) Overwritten(token spool.Token) bool {
	for _, buffer := range s.Buffers {
		if buffer.ID() == token.BufferID {
			return token.Position < buffer.OverwrittenBefore()
		}
	}
	return true
}

func (m *Manager) readActive() (Configuration, error) {
	cfg, err := ReadConfiguration(sitefile.Path(m.site, rulesFilename))
	if errors.Is(err, fs.ErrNotExist) {
		cfg, err = defaultConfiguration(), nil
	}
	if err != nil {
		return cfg, err
	}
	if cfg.Buffers == nil {
		info, err := os.Stat(m.bufferPath("default"))
		if err != nil {
			return cfg, err
		}
		cfg.Buffers = []BufferSettings{{Name: "default", Size: sitefile.FormatCapacity(info.Size())}}
	}
	return withImplicitMetabufs(cfg), nil
}

// checkRulesLoaded requires mu. It refuses to save over changes to storage.yaml
// that are not loaded.
func (m *Manager) checkRulesLoaded() error {
	err := sitefile.CheckLoaded(sitefile.Path(m.site, rulesFilename), func() (bool, error) {
		cfg, err := m.readActive()
		return equalConfigurations(cfg, m.Active().Config), err
	})
	if errors.Is(err, sitefile.ErrNotLoaded) {
		return &Fault{fmt.Sprintf("%s %v", rulesFilename, sitefile.ErrNotLoaded), err}
	}
	if err == nil {
		m.unloadedWarned = false
	}
	return err
}

// draft requires mu.
func (m *Manager) draft() (Configuration, error) {
	cfg, err := ReadConfiguration(sitefile.Path(m.site, draftFilename))
	if errors.Is(err, fs.ErrNotExist) {
		return cloneConfiguration(m.Active().Config), nil
	}
	if _, system := errors.AsType[*fs.PathError](err); system {
		return cfg, err
	} else if err != nil {
		return cfg, &Fault{strings.Replace(err.Error(), sitefile.Path(m.site, draftFilename), draftFilename, 1), err}
	}
	return withImplicitMetabufs(cfg), nil
}

func (m *Manager) saveDraft(cfg Configuration) error {
	err := sitefile.UpdateYAML(sitefile.Path(m.site, draftFilename), withImplicitMetabufs(cfg))
	if errors.Is(err, sitefile.ErrNotSynced) {
		return notConfirmed("the change is staged", err)
	}
	return err
}

func (m *Manager) bufferPath(name string) string {
	return filepath.Join(m.dir, name+".cycbuff")
}

// Close closes every open buffer. The daemon calls it once nothing files
// any more.
func (m *Manager) Close() error {
	var errs []error
	for _, buffer := range m.Active().Buffers {
		errs = append(errs, buffer.Close())
	}
	return errors.Join(errs...)
}

func openBuffer(path string, size int64, options spool.Options) (*spool.Buffer, error) {
	buffer, err := spool.OpenWithOptions(path, options)
	if err != nil {
		return nil, unusable(path, fmt.Errorf("open buffer file %q: %w", path, err))
	}
	if buffer.Size() != size {
		_ = buffer.Close()
		return nil, unusable(path, fmt.Errorf("buffer file %q has size %s, expected %s", path, sitefile.FormatCapacity(buffer.Size()), sitefile.FormatCapacity(size)))
	}
	return buffer, nil
}

// unusable is the error for a file in the storage directory that cannot be a buffer.
func unusable(path string, err error) error {
	return &Fault{fmt.Sprintf("gonn cannot use the file %s in the storage directory as a buffer; nothing was changed", filepath.Base(path)), err}
}

type pendingBuffer struct {
	buffer        *spool.Buffer
	staged, final string
}

type preparedStorage struct {
	next      Snapshot
	additions []pendingBuffer
}

// checkProposal returns the layout of cfg if it can take the place of current. Only
// retiring and removing change a buffer that is there.
func checkProposal(cfg Configuration, current Snapshot) (storageLayout, error) {
	layout, err := compile(cfg)
	if err != nil {
		return storageLayout{}, err
	}
	for name, buffer := range current.Buffers {
		if layout.buffers[name] != (bufferDefinition{size: buffer.Size(), retired: buffer.retired}) {
			return storageLayout{}, fmt.Errorf("storage sync cannot remove, resize, or change the retirement of buffer %q", name)
		}
	}
	for _, entry := range cfg.Buffers {
		if _, exists := current.Buffers[entry.Name]; !exists && entry.Retired {
			return storageLayout{}, fmt.Errorf("new buffer %q cannot be retired before activation", entry.Name)
		}
	}
	return layout, nil
}

// prepare makes the buffers that cfg adds, and reports how many of them are done.
func (m *Manager) prepare(ctx context.Context, cfg Configuration, current Snapshot) (*preparedStorage, error) {
	layout, err := checkProposal(cfg, current)
	if err != nil {
		return nil, err
	}
	p := &preparedStorage{next: Snapshot{Config: cfg, Rules: layout.rules, Buffers: maps.Clone(current.Buffers), generation: current.generation + 1}}
	total := int64(len(cfg.Buffers) - len(current.Buffers)) // It has all that are there.
	for _, entry := range cfg.Buffers {
		if _, exists := p.next.Buffers[entry.Name]; exists {
			continue
		}
		control.ReporterOf(ctx).Progress(int64(len(p.additions)), total)
		addition, err := m.prepareBuffer(entry.Name, layout.buffers[entry.Name].size)
		if err != nil {
			return nil, errors.Join(err, p.discard())
		}
		p.next.Buffers[entry.Name] = &Buffer{Buffer: addition.buffer}
		p.additions = append(p.additions, addition)
	}
	if len(p.additions) != 0 {
		control.ReporterOf(ctx).Progress(total, total)
		// Persist all buffer links before publishing a manifest that uses them.
		if err := syncDirectory(m.dir); err != nil {
			return nil, errors.Join(err, p.discard())
		}
	}
	return p, nil
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(disksync.File(dir), dir.Close())
}

func stagedBufferPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".pending")
}

func removePublishedBufferLink(path string) {
	staged := stagedBufferPath(path)
	stagedInfo, err := existingRegularFile(staged)
	if err != nil || stagedInfo == nil {
		return
	}
	finalInfo, err := existingRegularFile(path)
	if err != nil || finalInfo == nil || !os.SameFile(finalInfo, stagedInfo) {
		return
	}
	if err := os.Remove(staged); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("remove published buffer staging link", "path", staged, "error", err)
	}
}

func (m *Manager) prepareBuffer(name string, size int64) (pendingBuffer, error) {
	if err := m.finishRemoval(name); err != nil {
		return pendingBuffer{}, err
	}
	path := m.bufferPath(name)
	staged := stagedBufferPath(path)
	finalInfo, err := existingRegularFile(path)
	if err != nil {
		return pendingBuffer{}, err
	}
	stagedInfo, err := existingRegularFile(staged)
	if err != nil {
		return pendingBuffer{}, err
	}
	if finalInfo != nil && (stagedInfo == nil || !os.SameFile(finalInfo, stagedInfo)) {
		return pendingBuffer{}, &Fault{fmt.Sprintf("the storage directory already has a file for a buffer %s, which gonn does not use; nothing was changed", name),
			fmt.Errorf("buffer path %s already exists", path)}
	}
	if stagedInfo == nil {
		if err := spool.Create(staged, size); err != nil {
			return pendingBuffer{}, err
		}
	}
	buffer, err := openBuffer(staged, size, m.options)
	if err != nil && finalInfo == nil && errors.Is(err, spool.ErrInvalidFile) {
		// An interrupted allocation can leave only the temporary file. Retry
		// under the same reserved name without adopting an unrelated final file.
		if removeErr := os.Remove(staged); removeErr != nil {
			return pendingBuffer{}, errors.Join(err, removeErr)
		}
		if createErr := spool.Create(staged, size); createErr != nil {
			return pendingBuffer{}, createErr
		}
		buffer, err = openBuffer(staged, size, m.options)
	}
	if err != nil {
		return pendingBuffer{}, err
	}
	if finalInfo == nil {
		if err := os.Link(staged, path); err != nil {
			return pendingBuffer{}, errors.Join(err, buffer.Close(), os.Remove(staged))
		}
	}
	return pendingBuffer{buffer: buffer, staged: staged, final: path}, nil
}

func existingRegularFile(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil, unusable(path, fmt.Errorf("buffer path %s must be a regular file", path))
	}
	return info, err
}

func (p *preparedStorage) discard() error {
	var errs []error
	for _, addition := range p.additions {
		errs = append(errs, addition.buffer.Close(), os.Remove(addition.final), os.Remove(addition.staged))
	}
	return errors.Join(errs...)
}
