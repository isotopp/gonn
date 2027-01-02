package storage

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/articles"
)

// oldestArticlePage and oldestArticlePages bound the search for the oldest
// article whose record is still in the spool. The wrap sweep clears
// overwritten references within seconds, so the search normally stops at
// the first reference.
const (
	oldestArticlePage  = 64
	oldestArticlePages = 16
)

// referenceCounts caches each cycbuff's reference count by buffer
// incarnation. A buffer that has not been counted yet has no entry.
type referenceCounts struct {
	mu     sync.Mutex
	counts map[[16]byte]int64
	// total is the sum of the last pass that counted every buffer, and last the
	// newest history ID before it. Without such a pass complete is false.
	total, last int64
	complete    bool
}

func (c *referenceCounts) get(id [16]byte) (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	count, ok := c.counts[id]
	return count, ok
}

// WatchReferences counts each buffer's references for Stats at start
// and then once per interval, until ctx ends or the returned function is
// called; that function waits for the counting to stop. Each count is its own short read, so no WAL snapshot
// spans the whole pass, and filing is never blocked.
func (m *Manager) WatchReferences(ctx context.Context, interval time.Duration) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := m.countReferences(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("count buffer references", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// CountedArticles returns how many articles the buffers had when WatchReferences
// last counted them all, and the newest history ID of that time. So there are now
// at most as many as that and the IDs given out since. It is false before the
// first count.
func (m *Manager) CountedArticles() (count, last int64, counted bool) {
	m.counts.mu.Lock()
	defer m.counts.mu.Unlock()
	return m.counts.total, m.counts.last, m.counts.complete
}

func (m *Manager) countReferences(ctx context.Context) error {
	last, failed := m.history.LastID(ctx)
	active := m.Active()
	counts := make(map[[16]byte]int64, len(active.Buffers))
	var total int64
	for _, buffer := range active.Buffers {
		count, err := m.history.CountBufferReferences(ctx, buffer.ID())
		if err != nil {
			failed = err
			continue
		}
		counts[buffer.ID()] = count
		total += count
	}
	cache := &m.counts
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if failed != nil {
		// Keep the previous counts of buffers that could not be counted.
		for id, count := range cache.counts {
			if _, ok := counts[id]; !ok {
				counts[id] = count
			}
		}
	} else {
		cache.total, cache.last, cache.complete = total, last, true
	}
	cache.counts = counts
	return failed
}

// Stats is the storage section of gonn stats. The daemon sends it as JSON
// in the control reply; the client prints it as JSON or as the text of
// Text. Sizes are in bytes, times are RFC 3339, and a value that could
// not be read is null with the error in the field named after it with an
// _error suffix. The figures are approximate: the article count is the
// cached number of references, and the oldest article is the oldest
// reference whose record is still in the spool.
type Stats struct {
	// Metabufs are in configuration order.
	Metabufs []MetabufStats `json:"metabufs"`
	// Buffers holds each buffer once: the members of each metabuf in
	// member order, then the buffers no metabuf lists, sorted by name.
	Buffers []BufferStats `json:"buffers"`
}

// ArticleTimes is when an article was posted and when it arrived here.
type ArticleTimes struct {
	Arrived time.Time `json:"arrived"`
	Posted  time.Time `json:"posted"`
}

// MetabufStats sums the figures of a metabuf's members.
type MetabufStats struct {
	Name     string   `json:"name"`
	Members  []string `json:"members"`
	Articles *int64   `json:"articles"`
	// Oldest and Newest are null when no member holds an article.
	Oldest             *ArticleTimes `json:"oldest"`
	OldestError        string        `json:"oldest_error,omitempty"`
	Newest             *ArticleTimes `json:"newest"`
	NewestError        string        `json:"newest_error,omitempty"`
	CurrentMember      *string       `json:"current_member"`
	CurrentMemberError string        `json:"current_member_error,omitempty"`
	// Horizon is the history ID of the newest overwritten article, 0
	// while nothing has been overwritten; HorizonArrived is its arrival,
	// null if there is none or it is not known.
	Horizon             *int64     `json:"horizon"`
	HorizonError        string     `json:"horizon_error,omitempty"`
	HorizonArrived      *time.Time `json:"horizon_arrived"`
	HorizonArrivedError string     `json:"horizon_arrived_error,omitempty"`
}

// BufferStats is one buffer's figures.
type BufferStats struct {
	Name string `json:"name"`
	// Metabuf is the metabuf the buffer is a member of, or empty.
	Metabuf string `json:"metabuf"`
	// State is active or retired.
	State string `json:"state"`
	// CapacityBytes is the file size; UsedBytes of the DataBytes of its
	// data area hold records.
	CapacityBytes        int64         `json:"capacity_bytes"`
	UsedBytes            int64         `json:"used_bytes"`
	DataBytes            int64         `json:"data_bytes"`
	Articles             *int64        `json:"articles"`
	Oldest               *ArticleTimes `json:"oldest"`
	OldestError          string        `json:"oldest_error,omitempty"`
	Newest               *ArticleTimes `json:"newest"`
	NewestError          string        `json:"newest_error,omitempty"`
	Current              bool          `json:"current"`
	AutoRemove           bool          `json:"auto_remove"`
	ReadyForRemoval      *bool         `json:"ready_for_removal"`
	ReadyForRemovalError string        `json:"ready_for_removal_error,omitempty"`
}

// Stats reads the storage section of gonn stats. Nothing here takes a
// lock that filing needs: the current member is read from the recorded
// turn, not from the rotation.
func (m *Manager) Stats(ctx context.Context) Stats {
	active := m.Active()

	stats := Stats{Metabufs: []MetabufStats{}, Buffers: []BufferStats{}}
	listed := make(map[string]bool)
	for _, metabuf := range active.Config.Metabufs {
		var members []bufferMetrics
		for _, member := range metabuf.Members {
			listed[member] = true
			if metrics, ok := m.bufferMetrics(ctx, active, member); ok {
				members = append(members, metrics)
			}
		}
		current, err := m.currentMember(ctx, active, metabuf.Name)
		summary := metabufStats(metabuf, members, current, err)
		m.horizon(ctx, &summary)
		stats.Metabufs = append(stats.Metabufs, summary)
		for _, member := range members {
			stats.Buffers = append(stats.Buffers, member.stats(metabuf.Name, err == nil && member.name == current))
		}
	}
	var others []string
	for _, entry := range active.Config.Buffers {
		if !listed[entry.Name] {
			others = append(others, entry.Name)
		}
	}
	slices.Sort(others)
	for _, name := range others {
		if metrics, ok := m.bufferMetrics(ctx, active, name); ok {
			stats.Buffers = append(stats.Buffers, metrics.stats("", false))
		}
	}
	return stats
}

// Text reports the statistics as stable "name: value" lines. Each
// metabuf has a block of "storage metabuf <name> ..." lines followed by a
// block of "storage <buffer> ..." lines for each member in member order.
// Cycbuffs that no metabuf lists follow.
func (s Stats) Text() string {
	var out strings.Builder
	for _, metabuf := range s.Metabufs {
		metabuf.write(&out)
		for _, member := range metabuf.Members {
			for _, buffer := range s.Buffers {
				if buffer.Name == member && buffer.Metabuf == metabuf.Name {
					buffer.write(&out)
				}
			}
		}
	}
	for _, buffer := range s.Buffers {
		if buffer.Metabuf == "" {
			buffer.write(&out)
		}
	}
	return out.String()
}

// bufferMetrics holds the figures of one cycbuff for gonn stats.
type bufferMetrics struct {
	name     string
	settings BufferSettings
	buffer   *Buffer
	count    int64
	counted  bool
	oldest   articleResult
	newest   articleResult
	// readiness tells a retired cycbuff that is ready for removal from
	// one that still has references. An active cycbuff is never ready.
	readiness    removalReadiness
	readinessErr error
}

type articleResult struct {
	article articles.BufferArticle
	found   bool
	err     error
}

func (m *Manager) bufferMetrics(ctx context.Context, active Snapshot, name string) (bufferMetrics, bool) {
	index := bufferIndex(active.Config.Buffers, name)
	buffer := active.Buffers[name]
	if index < 0 || buffer == nil {
		return bufferMetrics{}, false
	}
	metrics := bufferMetrics{name: name, settings: active.Config.Buffers[index], buffer: buffer}
	metrics.count, metrics.counted = m.counts.get(buffer.ID())
	metrics.oldest.article, metrics.oldest.found, metrics.oldest.err = m.oldestRetainedArticle(ctx, buffer)
	metrics.newest.article, metrics.newest.found, metrics.newest.err = m.history.NewestBufferArticle(ctx, buffer.ID())
	metrics.readiness, metrics.readinessErr = m.removalReadiness(ctx, metrics.settings.Retired, buffer)
	return metrics, true
}

func (m bufferMetrics) stats(metabuf string, current bool) BufferStats {
	state := "active"
	if m.settings.Retired {
		state = "retired"
	}
	used, capacity := m.buffer.Fill()
	stats := BufferStats{
		Name: m.name, Metabuf: metabuf, State: state,
		CapacityBytes: m.buffer.Size(), UsedBytes: used, DataBytes: capacity,
		Articles: count(m.count, m.counted),
		Current:  current, AutoRemove: m.settings.AutoRemove,
	}
	stats.Oldest, stats.OldestError = m.oldest.times()
	stats.Newest, stats.NewestError = m.newest.times()
	if m.readinessErr != nil {
		stats.ReadyForRemovalError = m.readinessErr.Error()
	} else {
		ready := m.readiness.ready()
		stats.ReadyForRemoval = &ready
	}
	return stats
}

func (b BufferStats) write(out *strings.Builder) {
	prefix := "storage " + b.Name
	fmt.Fprintf(out, "%s state: %s\n%s capacity bytes: %d\n%s fill: %.1f%%\n",
		prefix, b.State, prefix, b.CapacityBytes, prefix, 100*float64(b.UsedBytes)/float64(b.DataBytes))
	writeCount(out, prefix, b.Articles)
	writeArticleTimes(out, prefix+" oldest", b.Oldest, b.OldestError)
	writeArticleTimes(out, prefix+" newest", b.Newest, b.NewestError)
	ready := "no"
	switch {
	case b.ReadyForRemoval == nil:
		ready = fmt.Sprintf("unknown (%s)", b.ReadyForRemovalError)
	case *b.ReadyForRemoval:
		ready = "yes"
	}
	fmt.Fprintf(out, "%s current: %s\n%s auto-remove: %s\n%s ready for removal: %s\n",
		prefix, yesNo(b.Current), prefix, yesNo(b.AutoRemove), prefix, ready)
}

// metabufStats sums the members' counts and picks the oldest and newest
// article across them in filing order.
func metabufStats(metabuf MetabufSettings, members []bufferMetrics, current string, currentErr error) MetabufStats {
	var total int64
	counted := true
	var oldest, newest articleResult
	for _, member := range members {
		total += member.count
		counted = counted && member.counted
		oldest = pickArticle(oldest, member.oldest, func(a, b int64) bool { return a < b })
		newest = pickArticle(newest, member.newest, func(a, b int64) bool { return a > b })
	}
	stats := MetabufStats{Name: metabuf.Name, Members: append([]string{}, metabuf.Members...), Articles: count(total, counted)}
	stats.Oldest, stats.OldestError = oldest.times()
	stats.Newest, stats.NewestError = newest.times()
	switch {
	case currentErr != nil:
		stats.CurrentMemberError = currentErr.Error()
	case current != "":
		stats.CurrentMember = &current
	}
	return stats
}

func (s MetabufStats) write(out *strings.Builder) {
	prefix := "storage metabuf " + s.Name
	fmt.Fprintf(out, "%s members: %s\n", prefix, strings.Join(s.Members, ", "))
	writeCount(out, prefix, s.Articles)
	writeArticleTimes(out, prefix+" oldest", s.Oldest, s.OldestError)
	writeArticleTimes(out, prefix+" newest", s.Newest, s.NewestError)
	current := "none"
	switch {
	case s.CurrentMemberError != "":
		current = fmt.Sprintf("unknown (%s)", s.CurrentMemberError)
	case s.CurrentMember != nil:
		current = *s.CurrentMember
	}
	fmt.Fprintf(out, "%s current member: %s\n", prefix, current)
	if s.Horizon == nil {
		unknown := fmt.Sprintf("unknown (%s)", s.HorizonError)
		fmt.Fprintf(out, "%s horizon: %s\n%s horizon arrived: %s\n", prefix, unknown, prefix, unknown)
		return
	}
	arrived := "none"
	switch {
	case s.HorizonArrivedError != "":
		arrived = fmt.Sprintf("unknown (%s)", s.HorizonArrivedError)
	case s.HorizonArrived != nil:
		arrived = s.HorizonArrived.Format(time.RFC3339)
	}
	fmt.Fprintf(out, "%s horizon: %d\n%s horizon arrived: %s\n", prefix, *s.Horizon, prefix, arrived)
}

// pickArticle keeps the first error, and otherwise the found article whose
// history ID is preferred.
func pickArticle(kept, next articleResult, preferred func(a, b int64) bool) articleResult {
	switch {
	case kept.err != nil:
		return kept
	case next.err != nil:
		return next
	case !next.found:
		return kept
	case !kept.found || preferred(next.article.HistoryID, kept.article.HistoryID):
		return next
	}
	return kept
}

// currentMember names the member the metabuf's next article goes to, from
// the recorded turn and this snapshot, without the rotation's turn lock.
// Every switch is recorded before an article goes to the new member, so
// the recorded turn, read by the rotation's recovery rule, names the
// current member. It returns "" when the metabuf has no active member.
func (m *Manager) currentMember(ctx context.Context, active Snapshot, metabuf string) (string, error) {
	members := active.activeMembers(metabuf)
	if len(members) == 0 {
		return "", nil
	}
	turn, found, err := m.history.MetabufTurn(ctx, metabuf)
	if err != nil {
		return "", err
	}
	member, _ := active.recoveredMember(metabuf, members, turn, found)
	return member, nil
}

// horizon adds the metabuf's ring horizon as a history ID, 0 while
// nothing has been overwritten, and the arrival time of that article, which the
// metabuf's state keeps, if it is known.
func (m *Manager) horizon(ctx context.Context, stats *MetabufStats) {
	horizon, err := m.history.MetabufHorizon(ctx, stats.Name)
	if err != nil {
		stats.HorizonError = err.Error()
		return
	}
	stats.Horizon = &horizon
	if horizon == 0 {
		return
	}
	at, found, err := m.history.HistoryArrival(ctx, horizon)
	switch {
	case err != nil:
		stats.HorizonArrivedError = err.Error()
	case found:
		stats.HorizonArrived = &at
	}
}

// count is the reference count, or nil while it is not counted yet.
func count(n int64, counted bool) *int64 {
	if !counted {
		return nil
	}
	return &n
}

func writeCount(out *strings.Builder, prefix string, count *int64) {
	if count != nil {
		fmt.Fprintf(out, "%s articles: %d\n", prefix, *count)
	} else {
		fmt.Fprintf(out, "%s articles: pending\n", prefix)
	}
}
func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// oldestRetainedArticle steps through the buffer's references in filing
// order from the first, skipping references whose record the spool has
// overwritten. It reports nothing found if no retained record turns up
// within the search bound.
func (m *Manager) oldestRetainedArticle(ctx context.Context, buffer *Buffer) (articles.BufferArticle, bool, error) {
	var after int64
	for range oldestArticlePages {
		page, err := m.history.BufferArticlesAfter(ctx, buffer.ID(), after, oldestArticlePage)
		if err != nil || len(page) == 0 {
			return articles.BufferArticle{}, false, err
		}
		if article, found, err := firstRetained(buffer, page); found || err != nil {
			return article, found, err
		}
		after = page[len(page)-1].HistoryID
	}
	return articles.BufferArticle{}, false, fmt.Errorf("more than %d overwritten references", oldestArticlePage*oldestArticlePages)
}

// firstRetained holds the buffer's reading lock, like expiry, to keep the
// buffer from being closed while it is read. Filings continue meanwhile.
func firstRetained(buffer *Buffer, page []articles.BufferArticle) (articles.BufferArticle, bool, error) {
	buffer.reading.RLock()
	defer buffer.reading.RUnlock()
	for _, article := range page {
		available, err := buffer.Available(article.Token)
		if err != nil || available {
			return article, available, err
		}
	}
	return articles.BufferArticle{}, false, nil
}

// times is the article's times, nil when none was found, or the error.
func (r articleResult) times() (*ArticleTimes, string) {
	switch {
	case r.err != nil:
		return nil, r.err.Error()
	case r.found:
		return &ArticleTimes{Arrived: r.article.ArrivedAt, Posted: r.article.PostedAt}, ""
	}
	return nil, ""
}

func writeArticleTimes(out *strings.Builder, prefix string, times *ArticleTimes, err string) {
	arrived, posted := "none", "none"
	switch {
	case err != "":
		arrived = fmt.Sprintf("unknown (%s)", err)
		posted = arrived
	case times != nil:
		arrived = times.Arrived.Format(time.RFC3339)
		posted = times.Posted.Format(time.RFC3339)
	}
	fmt.Fprintf(out, "%s arrived: %s\n%s posted: %s\n", prefix, arrived, prefix, posted)
}
