package outbound

import (
	"errors"
	"log/slog"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
)

// peerDelivery works off one peer's queue over up to the agreed number of
// connections. One goroutine, run, is the owner: it alone reads the queue for
// work, hands the entries out in batches, and opens and closes connections.
// Each connection has a goroutine of its own, serve, which delivers one batch
// at a time and reports to the owner through events.
//
// An entry is with at most one connection at a time, because the queue gives it
// out once: see peerqueue.Queue.Take. Whatever way a batch ends, its connection
// first settles, defers or releases every entry of it and only then reports, so
// the owner's next read finds what is left. The owner releases what it took and
// did not hand out.
type peerDelivery struct {
	// These do not change, and the connections' goroutines use them too.
	service *Service
	link    *peerflow.OutboundLink
	peer    peers.Peer
	// agreement is the peer's.
	agreement agreement
	now       func() time.Time
	events    chan connectionEvent

	// The rest belongs to the owner.

	// ready is what the owner took from the queue and has not handed out, in
	// the order to offer it. It takes more once all of them are handed out.
	queue *peerqueue.Queue
	ready []peerqueue.Entry
	// share is how many of ready a streaming connection takes at a time.
	share int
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
	// before is how many offers the peer had answered when the connection was made,
	// over all connections, and seen how many at its latest report.
	before, seen int64
	beside       int // How many were open when it was dialed.
	idleSince    time.Time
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
	queue   *peerqueue.Queue
	entries []peerqueue.Entry
	rested  bool
}

// connectionEvent is a connection's report to the owner. Without connected or
// ended, the connection has finished its batch and can take another.
type connectionEvent struct {
	connection *outboundConnection
	connected  bool
	ended      bool
	err        error // Why it ended, if not for lack of work.
}

// connectFailure is an error that kept a session from starting, or a refusal
// of a legacy feed.
type connectFailure struct{ err error }

func (f *connectFailure) Error() string { return f.err.Error() }
func (f *connectFailure) Unwrap() error { return f.err }

// stepError says in which step a connection failed.
type stepError struct {
	step counters.DeliveryStep
	err  error
}

func (e *stepError) Error() string { return e.err.Error() }
func (e *stepError) Unwrap() error { return e.err }

// stepOf returns where a connection failed with err.
func stepOf(err error) counters.DeliveryStep {
	if failed, found := errors.AsType[*stepError](err); found {
		return failed.step
	}
	if _, found := errors.AsType[*connectFailure](err); found {
		return counters.StepConnect
	}
	if network, found := errors.AsType[net.Error](err); errors.Is(err, errNoReply) || found && network.Timeout() {
		return counters.StepTimeout
	}
	return counters.StepSession
}

// deliverPeer delivers until the queue has had no eligible work for
// outboundIdleTime, the link retires, or the peer's agreement changes. A
// change ends the worker so the dispatcher starts a new one with the new
// settings. It returns once every connection has ended, with an error if the
// queue cannot be read or the last connection failed.
func (s *Service) deliverPeer(link *peerflow.OutboundLink, peer peers.Peer, now func() time.Time, further *furtherBackoff) error {
	d := &peerDelivery{
		service: s, link: link, peer: peer, agreement: agreementOf(peer), now: now, further: further,
		events: make(chan connectionEvent),
	}
	return d.run()
}

func (d *peerDelivery) run() error {
	var running sync.WaitGroup
	defer running.Wait()
	defer func() {
		if len(d.ready) != 0 {
			d.queue.Release(d.ready)
		}
	}()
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

// open is the number of connections whose session has started, for a peer with
// a login once that is accepted. It changes only in handle, when a connection
// reports, and in closeIdle; both publish it.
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
	d.stats().SetConnections(d.open())
}

func (d *peerDelivery) stats() *counters.Delivery { return d.service.stats.ForPeer(d.peer.Name) }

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
	if len(d.connections) >= d.agreement.ConnectionLimit() || d.open() == 0 ||
		d.further.holds(d.agreement, len(d.connections), d.now()) {
		return false
	}
	return !slices.ContainsFunc(d.connections, func(c *outboundConnection) bool { return !c.connected })
}

// readQueue takes the next entries.
func (d *peerDelivery) readQueue() error {
	queue, err := d.service.queues.open(d.peer.Name, false)
	if err != nil || queue == nil {
		return err
	}
	at := d.now()
	entries, err := queue.Take(at, queueCutoff(d.peer, at), outboundDeliveryBatch)
	if err != nil {
		return err
	}
	d.queue, d.ready = queue, entries
	// The window runs empty at the end of each batch, so with a full read,
	// which has more behind it, a connection takes two windows. A larger
	// batch would keep a slow connection busy long after the others ran out
	// of work. A short read is all there is, and is split evenly, but not
	// into less than a window.
	window, limit := d.service.streamWindow, d.agreement.ConnectionLimit()
	d.share = 2 * window
	if len(d.ready) < outboundDeliveryBatch {
		d.share = max(window, (len(d.ready)+limit-1)/limit)
	}
	return nil
}

// give hands the connection its next batch.
func (d *peerDelivery) give(c *outboundConnection) {
	size := d.share
	if d.agreement.ConnectionLimit() == 1 {
		size = outboundDeliveryBatch // Nobody to leave anything to.
	} else if c.connected && d.smallBatches(c) {
		size = outboundIHAVEBatch
	}
	size = min(size, len(d.ready))
	batch := deliveryBatch{queue: d.queue, entries: d.ready[:size:size], rested: c.rested}
	d.ready = d.ready[size:]
	c.state, c.rested = connectionBusy, false
	c.work <- batch // Does not block: an idle connection has no batch.
}

// smallBatches reports whether the connection, once it has a session, takes
// outboundIHAVEBatch entries at a time, to leave work for others.
func (d *peerDelivery) smallBatches(c *outboundConnection) bool {
	return !c.streaming && d.agreement.ConnectionLimit() > 1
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
	c := event.connection
	switch {
	case event.ended:
		d.connections = slices.DeleteFunc(d.connections, func(other *outboundConnection) bool { return other == c })
		if event.err != nil && d.link.Context().Err() == nil {
			d.failed(c, event.err)
		} else if event.err == nil && c.seen != c.before {
			// The peer may have no answer to give for a long time.
			d.service.connections.succeeded(d.peer, d.now())
		}
	case event.connected:
		c.connected = true
		c.before = d.stats().Answered()
		c.seen = c.before
		// A legacy peer has not agreed to anything when the session starts: it can still
		// ask for a login at the first article.
		if !isLegacy(d.agreement) {
			d.service.connections.opened(d.peer, d.open())
		}
		if c.state == connectionDialing {
			c.state, c.idleSince = connectionIdle, d.now()
		}
	default:
		c.state, c.idleSince = connectionIdle, d.now()
		// Only an answer shows that the peer works: it may take the login and then hang.
		if answered := d.stats().Answered(); answered != c.seen {
			c.seen = answered
			d.service.connections.opened(d.peer, d.open())
			d.service.connections.succeeded(d.peer, d.now())
		}
	}
}

// failed decides what a failed connection means. If it was the only one,
// delivery ends and the dispatcher backs off from the peer. Otherwise the
// others go on, and only further connections wait.
func (d *peerDelivery) failed(c *outboundConnection, err error) {
	at, open, step := d.now(), d.open(), stepOf(err)
	d.stats().Failed(step, err, at)
	_, refused := errors.AsType[*connectFailure](err)
	if !refused {
		d.service.connections.sessionEnded(d.peer, at)
	}
	switch {
	case refused && open > 0:
		d.service.connections.additionalFailed(d.peer, open, step, err, at)
	case refused:
		d.service.connections.failed(d.peer, step, err, at)
	case d.stats().Answered() == c.before:
		// The others may hang as well, so they do not count as open here.
		d.service.connections.sessionFailed(d.peer, step, err, at)
	case open == 0:
		d.service.connections.brokeOff(d.peer, step, err, at)
	}
	refused = refused && open > 0
	if !slices.ContainsFunc(d.connections, func(c *outboundConnection) bool { return c.state != connectionClosing }) {
		d.err = err
		return
	}
	slog.Debug("outbound connection ended, others go on", "peer", d.peer.Name, "open", open, "error", err)
	if refused {
		d.further.refused = outboundBackoff{agreement: d.agreement, deadline: at.Add(outboundRefusedDelay)}
		d.further.open = c.beside // Others may have ended meanwhile.
	} else {
		d.further.broken = outboundBackoff{agreement: d.agreement, deadline: at.Add(outboundRetryDelay)}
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
			if refusal := d.legacyRefusal(last.err); refusal != nil {
				last.err = refusal
			}
			return
		}
		d.events <- connectionEvent{connection: c, connected: true}
	}
	for batch := range c.work {
		last.err = d.deliverBatch(c, batch)
		if last.err != nil || c.client == nil {
			return
		}
		d.events <- connectionEvent{connection: c}
	}
}

// connect starts the connection's session with the downstream.
func (d *peerDelivery) connect(c *outboundConnection) error {
	client, streaming, err := negotiateOutbound(d.link.Context(), d.service.site, d.agreement)
	if err != nil {
		return &connectFailure{err}
	}
	client.offerTimeout = d.service.offerTimeout
	c.client, c.streaming = client, streaming
	return nil
}

// deliverBatch offers one batch. It connects, if the connection has no
// session yet, only when an entry still has a body to send. The connection
// is without a session afterwards if there was no such entry, if the
// downstream closed it while it was idle, or if an offer had to be cut off;
// the owner then opens another for what is left.
func (d *peerDelivery) deliverBatch(c *outboundConnection, batch deliveryBatch) error {
	attempt := d.service.newAttempt(d.link, d.peer, batch, d.now)
	defer attempt.finish()
	err := d.offerBatch(c, batch, attempt)
	if refusal := d.legacyRefusal(err); refusal != nil {
		attempt.clearSuspicion()
		return refusal
	}
	return err
}

// legacyRefusal returns what err means if a legacy peer refuses the feed as
// such with it, and otherwise nil.
func (d *peerDelivery) legacyRefusal(err error) error {
	if !isLegacy(d.agreement) {
		return nil
	}
	return explainRefusal(err)
}

// offerBatch does the work of deliverBatch.
func (d *peerDelivery) offerBatch(c *outboundConnection, batch deliveryBatch, attempt *outboundAttempt) error {
	ctx := d.link.Context()
	// The check takes an IHAVE session a millisecond, too long for each of
	// its small batches while one follows the other.
	if c.client != nil && (batch.rested || !d.smallBatches(c)) && !c.client.alive() {
		c.close()
		return nil
	}

	entries := batch.entries
	for i, entry := range entries {
		raw := attempt.eligibleArticle(entry)
		if raw == nil {
			continue
		}
		if c.client == nil {
			if err := d.connect(c); err != nil {
				return err
			}
			if end := i + outboundIHAVEBatch; d.smallBatches(c) && end < len(entries) {
				// The batch was sized for streaming. Nothing past end has
				// been touched.
				attempt.release(entries[end:])
				entries = entries[:end]
			}
			d.events <- connectionEvent{connection: c, connected: true}
		}
		if c.streaming {
			return attempt.deliverStreamingBatch(ctx, c.client, entries[i:])
		}
		return attempt.deliverIHAVEBatch(ctx, c, entries[i:])
	}
	return nil
}
