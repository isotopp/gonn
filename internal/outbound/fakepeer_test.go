package outbound_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/outbound"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
)

// The delivery tests run a Service against a scripted fake downstream
// over TLS on a local listener, through the package's exported API: they
// file articles, queue them, run delivery with their own clock and ticks,
// and read the queue and the peer's counters.

const (
	fakePeer      = "down"
	fakeUser      = "remote-login"
	fakePassword  = "fixture-outbound"
	fakeIdentity  = "gonn.example"
	fakeGroup     = "local.test"
	fakeWait      = 30 * time.Second // Only guards against a hang; a sync can take seconds.
	articleLimit  = 128 << 10
	retryAdvance  = 3 * time.Second // more than the delivery retry delay
	streamDefault = 8
)

// script plays one downstream session after the greeting and login.
type script func(*wire) error

// wire is one authenticated session of the fake downstream.
type wire struct {
	conn   net.Conn
	reader *bufio.Reader
}

// expect reads one command line and checks it.
func (w *wire) expect(want string) error {
	line, err := w.reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read %q: %w", want, err)
	}
	if line != want+"\r\n" {
		return fmt.Errorf("received %q, expected %q", line, want)
	}
	return nil
}

// expectArticle reads a TAKETHIS or IHAVE data block and checks it.
func (w *wire) expectArticle(want string) error {
	body, err := nntpwire.ReadArticle(w.reader, articleLimit)
	if err != nil {
		return err
	}
	if string(body) != want {
		return fmt.Errorf("article bytes = %q, want %q", body, want)
	}
	return nil
}

// send writes reply lines, each without its CRLF, in one write.
func (w *wire) send(lines ...string) error {
	_, err := io.WriteString(w.conn, strings.Join(lines, "\r\n")+"\r\n")
	return err
}

// quiet reports an error if the client sends anything within d.
func (w *wire) quiet(d time.Duration) error {
	if err := w.conn.SetReadDeadline(time.Now().Add(d)); err != nil {
		return err
	}
	line, err := w.reader.ReadString('\n')
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return w.conn.SetReadDeadline(time.Now().Add(fakeWait))
	}
	return fmt.Errorf("received %q, %v while the window is full", line, err)
}

// streamingCapabilities answers CAPABILITIES with STREAMING.
func streamingCapabilities(w *wire) error {
	if err := w.expect("CAPABILITIES"); err != nil {
		return err
	}
	return w.send("101 Capabilities", "VERSION 2", "IHAVE", "streaming", ".")
}

// ihaveCapabilities answers CAPABILITIES without STREAMING.
func ihaveCapabilities(w *wire) error {
	if err := w.expect("CAPABILITIES"); err != nil {
		return err
	}
	return w.send("101 Capabilities", "VERSION 2", "IHAVE", ".")
}

// downstream is the fake peer. Each accepted connection plays the next
// queued script; one without a script is closed at once.
type downstream struct {
	t        testing.TB
	listener net.Listener
	scripts  chan script
	results  chan error
	sessions atomic.Int32
	ended    atomic.Int32
	handlers sync.WaitGroup
	// legacy is a peer without TLS and login. It records what it receives.
	legacy bool
	// silent is a legacy peer whose scripts send the greeting themselves.
	silent   bool
	mu       sync.Mutex
	received bytes.Buffer
}

// recorder is a connection of a legacy peer.
type recorder struct {
	net.Conn
	peer *downstream
}

func (r recorder) Read(p []byte) (int, error) {
	n, err := r.Conn.Read(p)
	r.peer.mu.Lock()
	defer r.peer.mu.Unlock()
	r.peer.received.Write(p[:n])
	return n, err
}

// transcript returns every byte the client sent, over all sessions.
func (d *downstream) transcript() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.received.String()
}

func newDownstream(t testing.TB, siteDir string, legacy bool) *downstream {
	t.Helper()
	files := site.TLSSettings{Certificate: "cert.pem", Key: "key.pem"}
	if err := site.GenerateCertificate(siteDir, files); err != nil {
		t.Fatal(err)
	}
	certificate, err := tls.LoadX509KeyPair(filepath.Join(siteDir, files.Certificate), filepath.Join(siteDir, files.Key))
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	d := &downstream{t: t, listener: listener, scripts: make(chan script, 256), results: make(chan error, 256), legacy: legacy}
	config := &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}
	d.handlers.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			d.handlers.Go(func() {
				if legacy {
					d.serve(recorder{conn, d})
				} else {
					d.serve(tls.Server(conn, config))
				}
			})
		}
	})
	return d
}

// play queues scripts for the next sessions, in order.
func (d *downstream) play(scripts ...script) {
	for _, s := range scripts {
		d.scripts <- s
	}
}

func (d *downstream) serve(conn net.Conn) {
	defer d.ended.Add(1)
	defer conn.Close()
	d.sessions.Add(1)
	var next script
	select {
	case next = <-d.scripts:
	default:
		return
	}
	_ = conn.SetDeadline(time.Now().Add(fakeWait))
	w := &wire{conn: conn, reader: bufio.NewReader(conn)}
	var err error
	if !d.silent {
		err = w.send("200 Fake downstream")
	}
	if err == nil && !d.legacy {
		err = d.login(w)
	}
	if err == nil {
		err = next(w)
	}
	d.results <- err
	if err != nil {
		return
	}
	// The session stays open until the client closes it, and nothing more
	// may arrive on it.
	_ = conn.SetDeadline(time.Time{})
	if line, err := w.reader.ReadString('\n'); err == nil {
		d.t.Errorf("unexpected command after the script: %q", line)
	}
}

func (d *downstream) login(w *wire) error {
	if err := w.expect("AUTHINFO USER " + fakeUser); err != nil {
		return err
	}
	if err := w.send("381 Password required"); err != nil {
		return err
	}
	if err := w.expect("AUTHINFO PASS " + fakePassword); err != nil {
		return err
	}
	return w.send("281 Authenticated")
}

// wait waits for the next session's script to end, and fails the test if
// the script failed.
func (d *downstream) wait(t testing.TB, step string) {
	t.Helper()
	select {
	case err := <-d.results:
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	case <-time.After(fakeWait):
		t.Fatalf("%s: the downstream session did not end", step)
	}
}

// waitEnded waits until n sessions have ended, so the client closed them.
func (d *downstream) waitEnded(t testing.TB, n int32) {
	t.Helper()
	deadline := time.Now().Add(fakeWait)
	for d.ended.Load() < n {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d downstream sessions ended", d.ended.Load(), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// harness is a Service delivering to one downstream, with a clock and
// ticks the test controls.
type harness struct {
	t       testing.TB
	site    string
	service *outbound.Service
	flow    *peerflow.Flow
	entry   peers.Peer // as published
	history *articles.Store
	buffer  *spool.Buffer
	// unreadable is there with harnessOptions.unreadable.
	unreadable *spool.Buffer
	peer       *downstream
	queued     time.Time
	offset     atomic.Int64
	frozen     atomic.Pointer[time.Time]
	ticks      chan time.Time
	ticked     atomic.Int64 // ticks delivery took since start
	stop       func()
}

type harnessOptions struct {
	window      int
	connections peers.Connections // 0: the default
	queue       peerqueue.Options
	// unreadable adds a second buffer, whose bodies cannot be read.
	unreadable bool
	legacy     bool // The peer has a legacy agreement.
}

func newHarness(t testing.TB, o harnessOptions) *harness {
	t.Helper()
	dir := t.TempDir()
	h := &harness{t: t, site: dir, queued: time.Now().Add(-time.Minute), ticks: make(chan time.Time)}
	h.peer = newDownstream(t, dir, o.legacy)

	buffer := newBuffer(t, filepath.Join(dir, "test.cycbuff"))
	h.buffer = buffer
	history := articlestest.Open(t, dir, articles.Options{})
	h.history = history

	everything, err := peers.CompileEffectiveSubscription("*", "*")
	if err != nil {
		t.Fatal(err)
	}
	h.entry = peers.Peer{Name: fakePeer, Subscription: peers.Subscription{Effective: everything}, Outbound: &peers.Outbound{
		Address: h.peer.listener.Addr().String(), Username: fakeUser, Password: fakePassword, TLSCA: "cert.pem",
		Connections: o.connections,
	}}
	if o.legacy {
		h.entry = legacyEntry(t, h.entry)
	}
	registry, err := peers.NewRegistry([]peers.Peer{h.entry})
	if err != nil {
		t.Fatal(err)
	}
	window := o.window
	if window == 0 {
		window = streamDefault
	}
	h.flow = peerflow.New(registry)
	buffers := map[string]*spool.Buffer{"test": buffer}
	if o.unreadable {
		h.unreadable = newBuffer(t, filepath.Join(dir, "unreadable.cycbuff"))
		buffers["unreadable"] = h.unreadable
	}
	h.service = outbound.New(outbound.Options{
		QueueOptions: func(string) peerqueue.Options { return o.queue },
		Site:         dir, QueueRoot: filepath.Join(dir, "queues"), StreamWindow: window,
		Flow: h.flow, History: history,
		Storage:  storage.Fixed(storage.Configuration{}, buffers, history),
		Settings: outbound.Settings{Registry: registry, TransitEnabled: true},
	})
	t.Cleanup(h.close)
	return h
}

func newBuffer(t testing.TB, path string) *spool.Buffer {
	t.Helper()
	if err := spool.Create(path, 1<<20); err != nil {
		t.Fatal(err)
	}
	buffer, err := spool.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return buffer
}

// publish changes the downstream's entry, or removes it when change is nil,
// as the daemon does for a command.
func (h *harness) publish(change func(*peers.Peer)) {
	h.t.Helper()
	var entries []peers.Peer
	if change != nil {
		if h.entry.Outbound != nil {
			agreement := *h.entry.Outbound
			h.entry.Outbound = &agreement
		}
		change(&h.entry)
		entries = []peers.Peer{h.entry}
	}
	registry, err := peers.NewRegistry(entries)
	if err != nil {
		h.t.Fatal(err)
	}
	h.flow.Publish(registry)
	h.service.Publish(outbound.Settings{Registry: registry, TransitEnabled: true})
}

func (h *harness) now() time.Time {
	at := time.Now()
	if frozen := h.frozen.Load(); frozen != nil {
		at = *frozen
	}
	return at.Add(time.Duration(h.offset.Load()))
}

// freeze stops the clock. From then on only retry and the test move it.
func (h *harness) freeze() {
	at := time.Now()
	h.frozen.Store(&at)
}

// add files an article and queues it for the downstream.
func (h *harness) add(id string) {
	h.t.Helper()
	h.queued = h.queued.Add(time.Millisecond)
	token, err := h.file(id, h.queued)
	if err != nil {
		h.t.Fatal(err)
	}
	h.enqueue(id, token, h.queued)
}

// addUnreadable queues an article whose body cannot be read.
func (h *harness) addUnreadable(id string) {
	h.t.Helper()
	h.queued = h.queued.Add(time.Millisecond)
	token, err := h.unreadable.Store([]byte(storedArticle(id)))
	if err == nil {
		err = h.unreadable.Close()
	}
	if err != nil {
		h.t.Fatal(err)
	}
	h.enqueue(id, token, h.queued)
}

func (h *harness) enqueue(id string, token spool.Token, at time.Time) {
	h.service.Enqueue("upstream", article.Parsed{MessageID: id, Newsgroups: []string{fakeGroup}}, token, at)
}

// addMany files n articles, many at a time, queues them one after the other, and
// returns their Message-IDs.
func (h *harness) addMany(n int) []string {
	h.t.Helper()
	ids := make([]string, n)
	tokens, errs := make([]spool.Token, n), make([]error, n)
	var filing sync.WaitGroup
	for i := range ids {
		ids[i] = fmt.Sprintf("<%d@many.test>", i)
		at := h.queued.Add(time.Duration(i+1) * time.Millisecond)
		filing.Go(func() { tokens[i], errs[i] = h.file(ids[i], at) })
	}
	filing.Wait()
	if err := errors.Join(errs...); err != nil {
		h.t.Fatal(err)
	}
	for i, id := range ids {
		h.queued = h.queued.Add(time.Millisecond)
		h.enqueue(id, tokens[i], h.queued)
	}
	return ids
}

func (h *harness) file(id string, at time.Time) (spool.Token, error) {
	token, err := h.buffer.Store([]byte(storedArticle(id)))
	if err != nil {
		return token, err
	}
	entry := articles.Article{
		History: articles.History{MessageID: id, PostedAt: at, ArrivedAt: at},
		Body:    &articles.BodyMetadata{Token: token, Newsgroups: []string{fakeGroup}, FiledGroups: []string{fakeGroup}},
	}
	return token, h.history.Record(h.t.Context(), entry, nil)
}

// start runs delivery; it dispatches once at once. Ticks follow every few
// milliseconds, so a test only has to move the clock.
func (h *harness) start() {
	ctx, cancel := context.WithCancel(h.t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.service.Run(ctx, h.now, h.ticks)
	}()
	ticking := make(chan struct{})
	go func() {
		defer close(ticking)
		// Pacing: the interval at which delivery looks at its queues.
		pace := time.NewTicker(5 * time.Millisecond)
		defer pace.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pace.C:
			}
			select {
			case <-ctx.Done():
				return
			case h.ticks <- h.now():
				h.ticked.Add(1)
			}
		}
	}()
	h.stop = sync.OnceFunc(func() {
		cancel()
		<-done
		<-ticking
	})
}

// retry moves the clock past the retry delay and dispatches, so deferred
// work and a peer that failed are offered again.
func (h *harness) retry() {
	h.t.Helper()
	h.offset.Add(int64(retryAdvance))
	select {
	case h.ticks <- h.now():
	case <-time.After(fakeWait):
		h.t.Fatal("delivery did not take a tick")
	}
}

// settle waits until delivery has taken a few ticks, before a check that it
// did nothing.
func (h *harness) settle() {
	h.t.Helper()
	enough := h.ticked.Load() + 10
	h.waitFor("ticks taken", func() bool { return h.ticked.Load() >= enough })
}

// redial moves the clock and dispatches until the downstream sees session
// n: a worker that failed may still be ending, and its retry delay starts
// from the clock when it ends.
func (h *harness) redial(n int32) {
	h.t.Helper()
	deadline := time.Now().Add(fakeWait)
	for h.peer.sessions.Load() < n {
		if time.Now().After(deadline) {
			h.t.Fatalf("the downstream saw %d sessions, want %d", h.peer.sessions.Load(), n)
		}
		h.retry()
		time.Sleep(20 * time.Millisecond)
	}
}

func (h *harness) close() {
	if h.stop != nil {
		h.stop()
	}
	_ = h.peer.listener.Close()
	h.peer.handlers.Wait()
	_ = h.service.Close()
	_ = h.history.Close(context.Background())
	_ = h.buffer.Close()
}

// queuedIDs returns the queued Message-IDs as they are on disk, in the order of
// peerqueue.Queue.Take.
func (h *harness) queuedIDs() []string {
	h.t.Helper()
	for _, open := range h.service.OpenQueues() {
		if err := open.Queue.Sync(); err != nil { // Saves what is settled.
			h.t.Fatal(err)
		}
	}
	entries, err := peerqueue.Read(filepath.Join(h.site, "queues", fakePeer))
	if err != nil {
		h.t.Fatal(err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.MessageID)
	}
	return ids
}

func (h *harness) wantWaiting(want int) {
	h.t.Helper()
	if got, err := h.service.Waiting(fakePeer); err != nil || got != want {
		h.t.Errorf("%d articles waiting, %v; want %d", got, err, want)
	}
}

// waitQueue waits until exactly the given IDs are queued, in the order of queuedIDs.
func (h *harness) waitQueue(want ...string) {
	h.t.Helper()
	deadline := time.Now().Add(fakeWait)
	for {
		got := h.queuedIDs()
		if slices.Equal(got, want) {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("queue = %q, want %q", got, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// counts returns the downstream's reply counts.
func (h *harness) counts() counters.Peer {
	return h.service.PeerCounters(fakePeer)
}

// waitDeferred waits until n deferrals are counted. The queue does not show when
// the peer has deferred an article: it is there before and after.
func (h *harness) waitDeferred(n int64) {
	h.t.Helper()
	h.waitFor("deferrals counted", func() bool { return h.counts().Deferred >= n })
}

func (h *harness) wantCounts(accepted, refused, deferred int64) {
	h.t.Helper()
	got := h.counts()
	if got.Accepted != accepted || got.Refused != refused || got.Deferred != deferred {
		h.t.Fatalf("counted accepted %d, refused %d, deferred %d; want %d, %d, %d",
			got.Accepted, got.Refused, got.Deferred, accepted, refused, deferred)
	}
}

func (h *harness) wantRoundTrips(command counters.Command, want int64) {
	h.t.Helper()
	// A reply is counted before its round trip.
	h.waitFor("round trips counted", func() bool { return h.counts().RoundTrips[command].Count >= want })
	if got := h.counts().RoundTrips[command].Count; got != want {
		h.t.Fatalf("round trips of command %d = %d, want %d", command, got, want)
	}
}

// storedArticle is an article as filed: its Path names this site, as
// admission stores it, it carries an Xref, and a body line needs
// dot-stuffing.
func storedArticle(id string) string {
	return "Path: " + fakeIdentity + "!!upstream!not-for-mail\r\nFrom: poster@example.net\r\nNewsgroups: " + fakeGroup + "\r\n" +
		"Subject: fixture\r\nMessage-ID: " + id + "\r\nXref: upstream " + fakeGroup + ":1\r\n\r\n" +
		".leading dot\r\nbody\r\n"
}

// sentArticle is the article as delivered: the stored Path unchanged,
// the Xref dropped.
func sentArticle(id string) string {
	return "Path: " + fakeIdentity + "!!upstream!not-for-mail\r\nFrom: poster@example.net\r\nNewsgroups: " + fakeGroup + "\r\n" +
		"Subject: fixture\r\nMessage-ID: " + id + "\r\n\r\n" +
		".leading dot\r\nbody\r\n"
}
