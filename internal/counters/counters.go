// Package counters counts articles and downstream replies since the daemon
// started. Admission and outbound record into them on the per-article path,
// so recording is atomic and does not allocate.
package counters

import (
	"sync"
	"sync/atomic"
	"time"

	"gonn/internal/spool"
	"gonn/internal/sqlbatch"
)

// TransferDisposition is the decision made for an offered or posted article.
type TransferDisposition uint8

const (
	TransferWanted TransferDisposition = iota
	TransferRefused
	TransferDeferred
	TransferRejected
	TransferAccepted
)

// DeliveryResult is a downstream's reply to an offered article.
type DeliveryResult uint8

const (
	DeliveryDeferred DeliveryResult = iota
	DeliveryAccepted
	DeliveryRefused
	DeliveryAborted
)

// Inbound counts articles by the decision made for them since the daemon
// started, whether they came from a feed or a reader post.
type Inbound struct {
	accepted, rejected, deferred atomic.Int64
	acceptedBytes                atomic.Int64
	// refused counts offers declined because the article is already known.
	refused atomic.Int64
}

// Record counts one decision. size is the article size, counted for
// accepted articles only.
func (c *Inbound) Record(disposition TransferDisposition, size int) {
	switch disposition {
	case TransferAccepted:
		c.accepted.Add(1)
		c.acceptedBytes.Add(int64(size))
	case TransferRefused:
		c.refused.Add(1)
	case TransferRejected:
		c.rejected.Add(1)
	case TransferDeferred:
		c.deferred.Add(1)
	}
}

// Snapshot reads the inbound counters. The caller fills in the start time,
// the filing statistics, the spools and the peers.
func (c *Inbound) Snapshot() Snapshot {
	return Snapshot{
		Accepted: c.accepted.Load(), Refused: c.refused.Load(), Rejected: c.rejected.Load(),
		Deferred: c.deferred.Load(), AcceptedBytes: c.acceptedBytes.Load(),
	}
}

// Delivery counts one downstream's replies since the daemon started.
type Delivery struct {
	accepted, refused, deferred atomic.Int64
}

// Record counts one reply. Aborted offers are not counted.
func (c *Delivery) Record(result DeliveryResult) {
	switch result {
	case DeliveryAccepted:
		c.accepted.Add(1)
	case DeliveryRefused:
		c.refused.Add(1)
	case DeliveryDeferred:
		c.deferred.Add(1)
	}
}

// Peer reads the counters as the named peer's snapshot. The caller fills in
// the waiting deliveries.
func (c *Delivery) Peer(name string) Peer {
	return Peer{Name: name, Accepted: c.accepted.Load(), Refused: c.refused.Load(), Deferred: c.deferred.Load()}
}

// Outbound holds the delivery counters of every downstream.
type Outbound struct {
	mu    sync.Mutex
	peers map[string]*Delivery
}

// ForPeer returns the named peer's counters, creating them on first use.
func (c *Outbound) ForPeer(name string) *Delivery {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.peers == nil {
		c.peers = make(map[string]*Delivery)
	}
	counters := c.peers[name]
	if counters == nil {
		counters = &Delivery{}
		c.peers[name] = counters
	}
	return counters
}

// Snapshot is one reading of the counters, for both renderings.
type Snapshot struct {
	Started                               time.Time
	Accepted, Refused, Rejected, Deferred int64
	AcceptedBytes                         int64
	Filings                               sqlbatch.Stats
	Spools                                []Spool
	Peers                                 []Peer
}

// Spool is one cycbuff's sync statistics.
type Spool struct {
	Name  string
	Syncs spool.SyncStats
}

// Peer is one downstream's reply counts and waiting deliveries.
type Peer struct {
	Name                        string
	Accepted, Refused, Deferred int64
	Waiting                     int64
	WaitingErr                  error
}
