package outbound_test

import (
	"fmt"
	"os"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
)

// queueDisk makes every write of a queue fail as on a full disk while full is
// set.
type queueDisk struct {
	full   atomic.Bool
	failed atomic.Int64
}

func (d *queueDisk) options() peerqueue.Options {
	return peerqueue.Options{Write: func(file *os.File, p []byte) (int, error) {
		if d.full.Load() {
			d.failed.Add(1)
			return 0, &os.PathError{Op: "write", Path: file.Name(), Err: syscall.ENOSPC}
		}
		return file.Write(p)
	}}
}

// On a full disk delivery goes on: every article is offered once, and what is
// settled stays so once there is space to save it.
func TestDeliveryWithAFullQueue(t *testing.T) {
	for _, connections := range []peers.Connections{1, 4} {
		t.Run(fmt.Sprint(connections), func(t *testing.T) {
			bothModes(t, func(t *testing.T, streams bool) {
				disk := new(queueDisk)
				h := newHarness(t, harnessOptions{queue: disk.options(), connections: connections, window: 64})
				ids := h.addMany(1500) // More than one read of the queue.
				disk.full.Store(true)
				m := newMarket(streams)
				m.serve(h, 100)
				m.release()
				h.start()
				m.wait(t, "every article", func() bool { return len(m.taken) == len(ids) })
				for range 20 {
					h.retry()
				}
				h.settle()
				h.wantWaiting(0)
				if left := h.queuedIDs(); len(left) == 0 || disk.failed.Load() == 0 {
					t.Errorf("%d writes failed, and %d articles are still queued on disk; want some", disk.failed.Load(), len(left))
				}
				disk.full.Store(false)
				h.waitQueue()
				m.mu.Lock()
				defer m.mu.Unlock()
				for _, id := range ids {
					if len(m.offers[id]) != 1 {
						t.Fatalf("%s was offered %d times", id, len(m.offers[id]))
					}
				}
				if !slices.Equal(m.doubled, nil) {
					t.Errorf("offered twice at once: %v", m.doubled)
				}
			})
		})
	}
}

// What the peer defers is offered again after the usual delay, and not at once.
func TestDeferredArticlesWithAFullQueue(t *testing.T) {
	t.Parallel()
	disk := new(queueDisk)
	h := newHarness(t, harnessOptions{queue: disk.options()})
	h.add("<later@example.net>")
	disk.full.Store(true)
	h.peer.play(func(w *wire) error {
		if err := streamingCapabilities(w); err != nil {
			return err
		}
		for _, code := range []string{"431", "438"} {
			if err := w.expect("CHECK <later@example.net>"); err != nil {
				return err
			}
			if err := w.send(code + " <later@example.net>"); err != nil {
				return err
			}
			if code == "431" {
				if err := w.quiet(50 * 1e6); err != nil {
					return err
				}
				h.offset.Add(int64(retryAdvance))
			}
		}
		return nil
	})
	h.start()
	h.peer.wait(t, "the second offer")
	h.settle()
	h.wantCounts(0, 1, 1)
	disk.full.Store(false)
	h.waitQueue()
}
