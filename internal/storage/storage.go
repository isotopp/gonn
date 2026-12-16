package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"gonn/internal/disksync"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/sitefile"
	"gonn/internal/spool"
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

// Buffer fences each spool append and its metadata filing against
// operator lifecycle changes and expiry. Filings hold the gate shared, so
// they can run concurrently and share metadata transactions. Lifecycle
// changes and expiry pages hold it exclusively. The gate never acquires
// the Manager's lock.
type Buffer struct {
	*spool.Buffer
	writers sync.RWMutex
	retired bool // Written under writers and the Manager's lock.
}

func (b *Buffer) beginWrite() (func(), bool) {
	b.writers.RLock()
	if b.retired {
		b.writers.RUnlock()
		return nil, false
	}
	return sync.OnceFunc(b.writers.RUnlock), true
}

// Manager owns the site's article storage. Its lock guards the active
// snapshot and the sync in progress.
type Manager struct {
	site, dir string
	options   spool.Options
	history   *metadata.Store
	rotation  *metabufRotation
	mu        sync.Mutex
	active    Snapshot // Published under mu.
	syncing   bool     // Under mu.
	// expiry is held while daily expiry runs (BeginExpiry) and during a
	// wrap sweep pass, which skips its turn when expiry holds it.
	expiry sync.Mutex
	counts referenceCounts
}

// Open opens the storage of the site in siteDir: it reads storage.yaml,
// finishes or undoes interrupted buffer removals, and opens each cycbuff
// in dir. history is the site's metadata store, which the daemon opens and
// closes; storage keeps the metabuf turns and ring horizons there.
func Open(siteDir, dir string, options spool.Options, history *metadata.Store) (*Manager, error) {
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
	manager.active = Snapshot{Config: cfg, Rules: layout.rules, Buffers: make(map[string]*Buffer, len(definitions))}
	for _, entry := range cfg.Buffers {
		definition := definitions[entry.Name]
		buffer, err := openBuffer(manager.bufferPath(entry.Name), definition.size, options)
		if err != nil {
			_ = manager.Close()
			return nil, err
		}
		manager.active.Buffers[entry.Name] = &Buffer{Buffer: buffer, retired: definition.retired}
		removePublishedBufferLink(manager.bufferPath(entry.Name))
	}
	return manager, nil
}

// Fixed returns a manager that serves already opened buffers under cfg,
// with history as its metadata store but without a site directory. A
// buffer is retired when cfg says so. It cannot sync or change buffers;
// daemon tests use it to run commands and expiry over spools they built
// by hand.
func Fixed(cfg Configuration, buffers map[string]*spool.Buffer, history *metadata.Store) *Manager {
	active := Snapshot{Config: cfg, Buffers: make(map[string]*Buffer, len(buffers))}
	for name, buffer := range buffers {
		index := bufferIndex(cfg.Buffers, name)
		active.Buffers[name] = &Buffer{Buffer: buffer, retired: index >= 0 && cfg.Buffers[index].Retired}
	}
	return &Manager{history: history, active: active}
}

// Active returns the published snapshot. It takes the Manager's lock
// briefly.
func (m *Manager) Active() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active
}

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

// draft requires mu.
func (m *Manager) draft() (Configuration, error) {
	cfg, err := ReadConfiguration(sitefile.Path(m.site, draftFilename))
	if errors.Is(err, fs.ErrNotExist) {
		return cloneConfiguration(m.active.Config), nil
	}
	if err != nil {
		return cfg, err
	}
	return withImplicitMetabufs(cfg), nil
}

func (m *Manager) saveDraft(cfg Configuration) error {
	return sitefile.UpdateYAML(sitefile.Path(m.site, draftFilename), withImplicitMetabufs(cfg))
}

func (m *Manager) bufferPath(name string) string {
	return filepath.Join(m.dir, name+".cycbuff")
}

// Close closes every open buffer. The daemon calls it once nothing files
// any more.
func (m *Manager) Close() error {
	var errs []error
	for _, buffer := range m.active.Buffers {
		errs = append(errs, buffer.Close())
	}
	return errors.Join(errs...)
}

func openBuffer(path string, size int64, options spool.Options) (*spool.Buffer, error) {
	buffer, err := spool.OpenWithOptions(path, options)
	if err != nil {
		return nil, fmt.Errorf("open buffer file %q: %w", path, err)
	}
	if buffer.Size() != size {
		_ = buffer.Close()
		return nil, fmt.Errorf("buffer file %q has size %s, expected %s", path, sitefile.FormatCapacity(buffer.Size()), sitefile.FormatCapacity(size))
	}
	return buffer, nil
}

type pendingBuffer struct {
	buffer        *spool.Buffer
	staged, final string
}

type preparedStorage struct {
	next      Snapshot
	additions []pendingBuffer
}

func (m *Manager) prepare(cfg Configuration, current Snapshot) (*preparedStorage, error) {
	layout, err := compile(cfg)
	if err != nil {
		return nil, err
	}
	definitions := layout.buffers

	p := &preparedStorage{next: Snapshot{Config: cfg, Rules: layout.rules, Buffers: maps.Clone(current.Buffers), generation: current.generation + 1}}
	for name, buffer := range current.Buffers {
		if definitions[name] != (bufferDefinition{size: buffer.Size(), retired: buffer.retired}) {
			return nil, fmt.Errorf("storage sync cannot remove, resize, or change the retirement of buffer %q", name)
		}
	}
	for _, entry := range cfg.Buffers {
		if _, exists := p.next.Buffers[entry.Name]; exists {
			continue
		}
		if entry.Retired {
			err := fmt.Errorf("new buffer %q cannot be retired before activation", entry.Name)
			return nil, errors.Join(err, p.discard())
		}
		addition, err := m.prepareBuffer(m.bufferPath(entry.Name), definitions[entry.Name].size)
		if err != nil {
			return nil, errors.Join(err, p.discard())
		}
		p.next.Buffers[entry.Name] = &Buffer{Buffer: addition.buffer}
		p.additions = append(p.additions, addition)
	}
	if len(p.additions) != 0 {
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

func (m *Manager) prepareBuffer(path string, size int64) (pendingBuffer, error) {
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
		return pendingBuffer{}, fmt.Errorf("buffer path %s already exists", path)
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
		return nil, fmt.Errorf("buffer path %s must be a regular file", path)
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
