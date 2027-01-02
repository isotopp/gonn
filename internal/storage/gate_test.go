package storage

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/spool"
)

// brokenStore is an article store that says it takes no articles, or cannot
// list references, if these are set.
type brokenStore struct {
	ArticleStore
	full, unread atomic.Pointer[error]
}

func (s *brokenStore) State() (articles.State, error) {
	if err := s.full.Load(); err != nil {
		return articles.Full, *err
	}
	return s.ArticleStore.State()
}

func (s *brokenStore) BufferReferencesAfter(ctx context.Context, buffer [16]byte, after, last int64, limit int) ([]articles.BufferReference, error) {
	if err := s.unread.Load(); err != nil {
		return nil, *err
	}
	return s.ArticleStore.BufferReferencesAfter(ctx, buffer, after, last, limit)
}

// openBroken returns a manager with the buffers default and extra in one
// metabuf.
func openBroken(t *testing.T) (*Manager, *brokenStore) {
	t.Helper()
	site := newTestSite(t)
	history := &brokenStore{ArticleStore: site.history}
	manager, err := Open(site.dir, site.storage, spool.Options{}, history)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	if _, err := manager.AddBuffer([]string{"extra", "64KiB", "default"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Sync(t.Context(), "", enoughRoom); err != nil {
		t.Fatal(err)
	}
	return manager, history
}

// store begins a filing to the current member, and returns its name.
func store(t *testing.T, manager *Manager, ctx context.Context) (member string, release func(), err error) {
	t.Helper()
	for {
		active := manager.Active()
		token, release, err := manager.Store(ctx, active, "default", []byte("article\r\n"), spool.Token{})
		if errors.Is(err, ErrMemberRetired) || errors.Is(err, ErrStaleStorage) {
			continue
		}
		for name, buffer := range active.Buffers {
			if err == nil && buffer.ID() == token.BufferID {
				return name, release, nil
			}
		}
		return "", nil, err
	}
}

// waitUntilShut returns once somebody has shut the gate of buffer.
func waitUntilShut(t *testing.T, buffer *Buffer) {
	t.Helper()
	for end := time.Now().Add(time.Minute); ; runtime.Gosched() {
		leave, _ := buffer.filings.TryEnter()
		if leave == nil {
			return
		}
		leave()
		if time.Now().After(end) {
			t.Fatal("nobody has shut the gate of the buffer for a minute")
		}
	}
}

// While drain and retire wait for a filing, everything else goes on, also other
// commands and a reload. Once the store takes no articles, they give up, and the
// filings that they kept out go on.
func TestCommandsWaitForAFilingWithoutALock(t *testing.T) {
	for name, command := range map[string]func(*Manager, context.Context, []string) (string, error){
		"drain": (*Manager).DrainBuffer, "retire": (*Manager).RetireBuffer,
	} {
		t.Run(name, func(t *testing.T) {
			manager, history := openBroken(t)
			current, release, err := store(t, manager, t.Context())
			if err != nil {
				t.Fatal(err)
			}
			buffer := manager.Active().Buffers[current]
			waiting := make(chan error, 1)
			go func() {
				_, err := command(manager, t.Context(), []string{current})
				waiting <- err
			}()
			waitUntilShut(t, buffer)

			// A filing that the gate keeps out gives up with its context, and
			// holds no turn lock, which the sync needs.
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			if _, _, err := store(t, manager, ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("a filing at the shut gate = %v", err)
			}
			if _, _, err := manager.TryStore(t.Context(), manager.Active(), "default", []byte("article\r\n"), spool.Token{}); !errors.Is(err, errBufferShut) {
				t.Fatalf("TryStore at the shut gate = %v", err)
			}
			kept := make(chan error, 1)
			go func() {
				_, release, err := store(t, manager, t.Context())
				if err == nil {
					release()
				}
				kept <- err
			}()
			reload, err := manager.PrepareReload()
			if err != nil {
				t.Fatal(err)
			}
			reload.Commit()
			_ = manager.Stats(t.Context())
			if _, err := manager.ListBuffers(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := manager.AddBuffer([]string{"third", "64KiB", "default"}); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-waiting:
				t.Fatalf("%s did not wait for the filing: %v", name, err)
			default:
			}

			full := fmt.Errorf("article store: %w", syscall.ENOSPC)
			history.full.Store(&full)
			if err := <-waiting; !errors.Is(err, syscall.ENOSPC) || !strings.Contains(err.Error(), "buffer "+current+" is unchanged") {
				t.Fatalf("%s = %v; want why it gave up", name, err)
			}
			if err := <-kept; err != nil {
				t.Fatalf("a filing after %s gave up: %v", name, err)
			}
			history.full.Store(nil)
			release()
			if _, err := command(manager, t.Context(), []string{current}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Filings overlap all the time here, so the gate is never free by itself.
func TestDrainAndRetireUnderSteadyFilings(t *testing.T) {
	manager, _ := openBroken(t)
	ctx, cancel := context.WithCancel(t.Context())
	var filed atomic.Int64
	var filings sync.WaitGroup
	for range 16 {
		filings.Go(func() {
			for ctx.Err() == nil {
				_, release, err := store(t, manager, ctx)
				if err != nil {
					if ctx.Err() == nil {
						t.Error(err)
					}
					return
				}
				time.Sleep(time.Millisecond)
				release()
				filed.Add(1)
			}
		})
	}
	began := time.Now()
	for range 20 {
		for before := filed.Load(); filed.Load() < before+16; {
			time.Sleep(100 * time.Microsecond)
		}
		for _, name := range []string{"default", "extra"} {
			if _, err := manager.DrainBuffer(t.Context(), []string{name}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := manager.RetireBuffer(t.Context(), []string{"extra"}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.RemoveBuffer(t.Context(), []string{"extra"}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("20 drains of each buffer took %v", took)
	}
	for before := filed.Load(); filed.Load() < before+16; {
		time.Sleep(100 * time.Microsecond)
	}
	cancel()
	filings.Wait()
}
