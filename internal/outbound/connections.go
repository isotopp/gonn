package outbound

import (
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"gonn/internal/peerflow"
	"gonn/internal/peers"
	"gonn/internal/queue"
)

// peerDelivery works off one peer's queue over up to the agreed number of
// connections. One goroutine, run, is the owner: it alone reads the queue for
// work, hands the entries out in batches, and opens and closes connections.
// Each connection has a goroutine of its own, serve, which delivers one batch
// at a time and reports to the owner through events.
//
// # Claims
//
// An entry handed to a connection is claimed until the connection reports
// that it is done with it, so it is with at most one connection at a time.
// The order of the steps makes that hold:
//
//  1. The owner reads the queue and leaves out what is claimed.
//  2. It claims the entries of a batch before it hands the batch over.
//  3. The connection offers them. At the end of the batch it commits the
//     result to the queue: settled entries are removed, unsettled ones get
//     a retry time.
//  4. Only then does it report, and the owner releases the claims.
//
// Reads and releases happen on the same goroutine, so none falls between a
// read and the look at the claims after it. A read that still saw an entry
// before step 3 therefore finds its claim in place, and a read after the
// release sees the committed result. If the commit failed because the disk is
// full, the result is remembered before the release, and step 1 leaves out the
// entry for that: see unwritten. After another error the entry is still queued
// without a claim, and is offered again: late, but not lost.
//
// A connection reports on every way out, through a defer, and the owner
// receives until every connection has ended, so no claim is stranded. An
// entry the connection did not get to is released as it is and goes to the
// next connection with room.
//
// Claims go by Message-ID, not sequence: should an entry vanish from the
// queue during its transfer and the article be queued anew, the new entry
// waits too.
type peerDelivery struct {
	// These do not change, and the connections' goroutines use them too.
	service *Service
	link    *peerflow.OutboundLink
	peer    peers.Peer
	now     func() time.Time
	events  chan connectionEvent

	// The rest belongs to the owner.

	// store and ready are the last read of the queue: entries that no
	// connection has taken, newest first. The queue is read again once all
	// of them are handed out.
	store *queue.Store
	ready []queue.Entry
	// share is how many of ready a streaming connection takes at a time.
	share   int
	claimed map[string]struct{}
	// waitingSince is when entries were first found waiting for a connection
	// to come free. It is zero from a look at the queue that finds none.
	waitingSince time.Time
	// further holds back further connections after one failed.
	further *furtherBackoff

	// connections are in the order they were opened.
	connections []*outboundConnection
	// err is why delivery ends early, if it does.
	err error
}

type connectionState int

const (
	connectionDialing connectionState = iota // A further one, without work yet.
	connectionIdle
	connectionBusy
	connectionClosing
)

// outboundConnection is one downstream session, kept open across batches
// while the peer has work. Its goroutine sets client and closes it.
type outboundConnection struct {
	client *outboundClient
	// streaming is set before the goroutine reports the connection.
	streaming bool
	work      chan deliveryBatch

	// The rest belongs to the peerDelivery's goroutine.
	state     connectionState
	connected bool
	beside    int // How many were open when it was dialed.
	idleSince time.Time
	// rested is whether the connection waited for its next batch, long
	// enough for the downstream to close it unnoticed.
	rested bool
}

func (c *outboundConnection) close() {
	if c.client != nil {
		c.client.close()
		c.client = nil
	}
}

// deliveryBatch is the work of one connection at a time.
type deliveryBatch struct {
	store   *queue.Store
	entries []queue.Entry
	rested  bool
}

// connectionEvent is a connection's report to the owner. It always gives
// back the claims on release. Without connected or ended, the connection has
// finished its batch and can take another.
type connectionEvent struct {
	connection *outboundConnection
	release    []queue.Entry
	connected  bool
	ended      bool
	err        error // Why it ended, if not for lack of work.
}

// connectFailure is an error that kept a session from starting.
type connectFailure struct{ err error }

func (f *connectFailure) Error() string { return f.err.Error() }
func (f *connectFailure) Unwrap() error { return f.err }

// deliverPeer delivers until the queue has had no eligible work for
// outboundIdleTime, the link retires, or the peer's agreement changes. A
// change ends the worker so the dispatcher starts a new one with the new
// settings. It returns once every connection has ended, with an error if the
// queue cannot be read or the last connection failed.
func (s *Service) deliverPeer(link *peerflow.OutboundLink, peer peers.Peer, now func() time.Time, further *furtherBackoff) error {
	d := &peerDelivery{
		service: s, link: link, peer: peer, now: now, further: further,
		claimed: make(map[string]struct{}),
		events:  make(chan connectionEvent),
	}
	return d.run()
}

func (d *peerDelivery) run() error {
	var running sync.WaitGroup
	defer running.Wait()
	wake := d.service.wake.forPeer(d.peer.Name)
	ending := d.link.Context().Done()
	for stopping := false; ; {
		// A retiring link (pause or purge) ends the worker, and the
		// dispatcher attaches a fresh one once the peer may deliver again.
		// Batches in progress end as the link allows.
		stopping = stopping || d.err != nil || d.link.Context().Err() != nil ||
			!d.service.flow.BeginOutbound(d.link, 0) || !d.service.isCurrent(d.peer)
		if !stopping {
			if d.err = d.handOut(&running); d.err != nil {
				stopping = true
			}
		}
		if stopping {
			ending = nil // Only the connections' last reports matter now.
		}
		d.closeIdle(stopping)
		if len(d.connections) == 0 {
			return d.err
		}
		select {
		case event := <-d.events:
			d.handle(event)
		case <-wake:
		case <-ending:
		}
	}
}

// open is the number of connections that are logged in. It changes only in
// handle, when a connection reports, and in closeIdle; both publish it.
func (d *peerDelivery) open() int {
	n := 0
	for _, c := range d.connections {
		if c.connected && c.state != connectionClosing {
			n++
		}
	}
	return n
}

// publishOpen shows the number of open connections to other goroutines. run
// returns only after the last connection has ended, so it leaves 0 behind.
func (d *peerDelivery) publishOpen() {
	d.service.stats.ForPeer(d.peer.Name).SetConnections(d.open())
}

// handOut gives every idle connection work and opens connections, as far as
// entries are waiting. The connection opened first comes first, so a trickle
// of articles keeps one connection busy and the others close.
func (d *peerDelivery) handOut(running *sync.WaitGroup) error {
	for {
		idle := slices.IndexFunc(d.connections, func(c *outboundConnection) bool { return c.state == connectionIdle })
		if idle < 0 && !d.mayConnect() {
			return nil
		}
		if len(d.ready) == 0 {
			if err := d.readQueue(); err != nil {
				return err
			}
			if len(d.ready) == 0 {
				d.waitingSince = time.Time{}
				return nil
			}
		}
		if idle >= 0 {
			d.give(d.connections[idle])
			continue
		}
		c := &outboundConnection{work: make(chan deliveryBatch, 1)}
		if len(d.connections) == 0 {
			// The first connection dials once it has found an article
			// that can still be sent.
			d.give(c)
		} else {
			at := d.now()
			if d.waitingSince.IsZero() {
				d.waitingSince = at
			}
			if at.Sub(d.waitingSince) < outboundFurtherDelay {
				return nil
			}
			// A further one connects before it takes work, so nothing
			// waits for a peer that refuses it.
			c.state, c.beside = connectionDialing, d.open()
		}
		d.connections = append(d.connections, c)
		running.Go(func() { d.serve(c) })
	}
}

// mayConnect reports whether another connection may open if entries are
// waiting: the first at any time; a further one within the agreement, one at
// a time, beside at least one that works.
func (d *peerDelivery) mayConnect() bool {
	if len(d.connections) == 0 {
		return true
	}
	if len(d.connections) >= d.peer.Outbound.ConnectionLimit() || d.open() == 0 ||
		d.further.holds(*d.peer.Outbound, len(d.connections), d.now()) {
		return false
	}
	return !slices.ContainsFunc(d.connections, func(c *outboundConnection) bool { return !c.connected })
}

// readQueue expires old entries and reads the next ones that no connection
// has. As claimed entries are still queued, and also those that could not be
// removed, the read is larger by their number: it returns an unclaimed entry if there is one, however many newer
// ones are claimed.
func (d *peerDelivery) readQueue() error {
	ctx := d.link.Context()
	store, err := d.service.queues.existingForPeer(ctx, d.peer.Name)
	if err != nil || store == nil {
		return err
	}
	slot, err := d.service.queues.slot(d.peer.Name)
	if err != nil {
		return err
	}
	at := d.now()
	if err := slot.unwritten.write(ctx, d.peer.Name, store, at); err != nil {
		return err
	}
	// Without space nothing is expired, but the read leaves it out.
	cutoff := at.Add(-d.peer.Outbound.QueueRetention())
	if _, err := store.Expire(ctx, cutoff, outboundDeliveryBatch); onlyFull(err) != nil {
		return err
	}
	entries, err := store.NewestEligible(ctx, cutoff, at, outboundDeliveryBatch+len(d.claimed)+slot.unwritten.count())
	if err != nil {
		return err
	}
	entries = slices.DeleteFunc(entries, func(entry queue.Entry) bool {
		_, claimed := d.claimed[entry.MessageID]
		return claimed || slot.unwritten.has(entry)
	})
	d.store, d.ready = store, entries[:min(len(entries), outboundDeliveryBatch)]
	// The window runs empty at the end of each batch, so with a full read,
	// which has more behind it, a connection takes two windows. A larger
	// batch would keep a slow connection busy long after the others ran out
	// of work. A short read is all there is, and is split evenly, but not
	// into less than a window.
	window, limit := d.service.streamWindow, d.peer.Outbound.ConnectionLimit()
	d.share = 2 * window
	if len(d.ready) < outboundDeliveryBatch {
		d.share = max(window, (len(d.ready)+limit-1)/limit)
	}
	return nil
}

// give hands the connection its next batch and claims the entries for it.
func (d *peerDelivery) give(c *outboundConnection) {
	size := d.share
	if d.peer.Outbound.ConnectionLimit() == 1 {
		size = outboundDeliveryBatch // Nobody to leave anything to.
	} else if c.connected && d.smallBatches(c) {
		size = outboundIHAVEBatch
	}
	size = min(size, len(d.ready))
	batch := deliveryBatch{store: d.store, entries: d.ready[:size:size], rested: c.rested}
	d.ready = d.ready[size:]
	for _, entry := range batch.entries {
		d.claimed[entry.MessageID] = struct{}{}
	}
	c.state, c.rested = connectionBusy, false
	c.work <- batch // Does not block: an idle connection has no batch.
}

// smallBatches reports whether the connection, once it has a session, takes
// outboundIHAVEBatch entries at a time, to leave work for others.
func (d *peerDelivery) smallBatches(c *outboundConnection) bool {
	return !c.streaming && d.peer.Outbound.ConnectionLimit() > 1
}

// closeIdle closes the connections that have been idle for
// outboundIdleTime, or every idle one.
func (d *peerDelivery) closeIdle(all bool) {
	defer d.publishOpen()
	at := d.now()
	for _, c := range d.connections {
		if c.state != connectionIdle {
			continue
		}
		c.rested = true
		if all || at.Sub(c.idleSince) >= outboundIdleTime {
			c.state = connectionClosing
			close(c.work)
		}
	}
}

// handle takes a connection's report.
func (d *peerDelivery) handle(event connectionEvent) {
	defer d.publishOpen()
	for _, entry := range event.release {
		delete(d.claimed, entry.MessageID)
	}
	c := event.connection
	switch {
	case event.ended:
		d.connections = slices.DeleteFunc(d.connections, func(other *outboundConnection) bool { return other == c })
		if event.err != nil && d.link.Context().Err() == nil {
			d.failed(c, event.err)
		}
	case event.connected:
		c.connected = true
		d.service.connections.succeeded(d.peer, d.open())
		if c.state == connectionDialing {
			c.state, c.idleSince = connectionIdle, d.now()
		}
	default:
		c.state, c.idleSince = connectionIdle, d.now()
	}
}

// failed decides what a failed connection means. If it was the only one,
// delivery ends and the dispatcher backs off from the peer. Otherwise the
// others go on, and only further connections wait.
func (d *peerDelivery) failed(c *outboundConnection, err error) {
	at, open := d.now(), d.open()
	refused := false
	if failure, found := errors.AsType[*connectFailure](err); found {
		if open == 0 {
			d.service.connections.failed(d.peer, failure.err, at)
		} else {
			d.service.connections.additionalFailed(d.peer, open, failure.err, at)
			refused = true
		}
	}
	if !slices.ContainsFunc(d.connections, func(c *outboundConnection) bool { return c.state != connectionClosing }) {
		d.err = err
		return
	}
	slog.Debug("outbound connection ended, others go on", "peer", d.peer.Name, "open", open, "error", err)
	if refused {
		d.further.refused = outboundBackoff{agreement: *d.peer.Outbound, deadline: at.Add(outboundRefusedDelay)}
		d.further.open = c.beside // Others may have ended meanwhile.
	} else {
		d.further.broken = outboundBackoff{agreement: *d.peer.Outbound, deadline: at.Add(outboundRetryDelay)}
	}
}

// serve runs one connection until the owner closes its work or it fails. A
// connection that starts without work connects first.
func (d *peerDelivery) serve(c *outboundConnection) {
	last := connectionEvent{connection: c, ended: true}
	defer func() {
		c.close()
		d.events <- last
	}()
	if len(c.work) == 0 {
		if last.err = d.connect(c); last.err != nil {
			return
		}
		d.events <- connectionEvent{connection: c, connected: true}
	}
	for batch := range c.work {
		last.release = batch.entries
		last.err = d.deliverBatch(c, batch, &last.release)
		if last.err != nil || c.client == nil {
			return
		}
		done := last.release
		last.release = nil
		d.events <- connectionEvent{connection: c, release: done}
	}
}

// connect starts the connection's session with the downstream.
func (d *peerDelivery) connect(c *outboundConnection) error {
	client, streaming, err := negotiateOutbound(d.link.Context(), d.service.site, *d.peer.Outbound)
	if err != nil {
		return &connectFailure{err}
	}
	c.client, c.streaming = client, streaming
	return nil
}

// deliverBatch offers one batch. It connects, if the connection has no
// session yet, only when an entry still has a body to send. The connection
// is without a session afterwards if there was no such entry, if the
// downstream closed it while it was idle, or if an offer had to be cut off;
// the owner then opens another for what is left. Claims that the connection
// gives back early are taken off held.
func (d *peerDelivery) deliverBatch(c *outboundConnection, batch deliveryBatch, held *[]queue.Entry) (err error) {
	ctx := d.link.Context()
	// The check takes an IHAVE session a millisecond, too long for each of
	// its small batches while one follows the other.
	if c.client != nil && (batch.rested || !d.smallBatches(c)) && !c.client.alive() {
		c.close()
		return nil
	}
	attempt := d.service.newAttempt(d.link, d.peer, batch.store, d.now)
	defer func() { err = errors.Join(err, attempt.finish(ctx)) }()

	entries := batch.entries
	for i, entry := range entries {
		raw, err := attempt.eligibleArticle(ctx, entry)
		if err != nil {
			return err
		}
		if raw == nil {
			continue
		}
		if c.client == nil {
			if err := d.connect(c); err != nil {
				return err
			}
			connected := connectionEvent{connection: c, connected: true}
			if end := i + outboundIHAVEBatch; d.smallBatches(c) && end < len(entries) {
				// The batch was sized for streaming. Nothing past end has
				// been touched.
				entries, connected.release = entries[:end], entries[end:]
				*held = entries
			}
			d.events <- connected
		}
		if c.streaming {
			return attempt.deliverStreamingBatch(ctx, c.client, entries[i:])
		}
		return attempt.deliverIHAVEBatch(ctx, c, entries[i:])
	}
	return nil
}
