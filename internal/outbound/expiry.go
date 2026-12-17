package outbound

import (
	"errors"
	"fmt"
	"time"

	"gonn/internal/peers"
)

// ExpireQueues prunes the queue of every peer in the published registry: it
// deletes the segments in which every entry is older than the peer's queue window
// at now, or its body is overwritten. It returns how many entries it removed
// and the joined errors of the peers whose queue failed; the other peers
// are still pruned.
func (s *Service) ExpireQueues(now time.Time) (int, error) {
	overwritten := s.storage.Active().Overwritten
	total := 0
	var errs []error
	for _, peer := range s.current().Registry.Entries() {
		queue, err := s.queues.open(peer.Name, false)
		if err == nil && queue != nil {
			var removed int
			removed, err = queue.Expire(queueCutoff(peer, now), overwritten)
			total += removed
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("expire outbound queue for %s: %w", peer.Name, err))
		}
	}
	return total, errors.Join(errs...)
}

// queueCutoff returns the time that is the peer's queue window before now.
func queueCutoff(peer peers.Peer, now time.Time) time.Time {
	var agreement peers.Outbound // Without one, the default window holds.
	if peer.Outbound != nil {
		agreement = *peer.Outbound
	}
	return now.Add(-agreement.QueueRetention())
}
