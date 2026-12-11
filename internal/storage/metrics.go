package storage

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"gonn/internal/metadata"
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
}

func (c *referenceCounts) get(id [16]byte) (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	count, ok := c.counts[id]
	return count, ok
}

// WatchReferences counts each buffer's references for StatsText at start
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
				slog.Warn("count cycbuff references", "error", err)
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

func (m *Manager) countReferences(ctx context.Context) error {
	active := m.Active()
	counts := make(map[[16]byte]int64, len(active.Buffers))
	var failed error
	for _, buffer := range active.Buffers {
		count, err := m.history.CountBufferReferences(ctx, buffer.ID())
		if err != nil {
			failed = err
			continue
		}
		counts[buffer.ID()] = count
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
	}
	cache.counts = counts
	return failed
}

// StatsText reports the storage section of gonn stats as stable
// "name: value" lines. Each metabuf, in configuration order, has a block of
// "storage metabuf <name> ..." lines followed by a block of
// "storage <cycbuff> ..." lines for each member in member order. Cycbuffs
// that no metabuf lists follow, sorted by name. The figures are
// approximate: the article count is the cached number of references, and
// the oldest article is the oldest reference whose record is still in the
// spool. Nothing here takes a lock that filing needs: the current member
// is read from the recorded turn, not from the rotation.
func (m *Manager) StatsText(ctx context.Context) string {
	active := m.Active()

	var out strings.Builder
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
		writeMetabufMetrics(&out, metabuf, members, current, err)
		m.writeHorizon(ctx, &out, metabuf.Name)
		for _, member := range members {
			member.write(&out, err == nil && member.name == current)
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
			metrics.write(&out, false)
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
	article metadata.BufferArticle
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

func (m bufferMetrics) write(out *strings.Builder, current bool) {
	prefix := "storage " + m.name
	state := "active"
	if m.settings.Retired {
		state = "retired"
	}
	used, capacity := m.buffer.Fill()
	fmt.Fprintf(out, "%s state: %s\n%s capacity bytes: %d\n%s fill: %.1f%%\n",
		prefix, state, prefix, m.buffer.Size(), prefix, 100*float64(used)/float64(capacity))
	writeCount(out, prefix, m.count, m.counted)
	writeBufferArticle(out, prefix+" oldest", m.oldest)
	writeBufferArticle(out, prefix+" newest", m.newest)
	ready := yesNo(m.readiness.ready())
	if m.readinessErr != nil {
		ready = fmt.Sprintf("unknown (%v)", m.readinessErr)
	}
	fmt.Fprintf(out, "%s current: %s\n%s auto-remove: %s\n%s ready for removal: %s\n",
		prefix, yesNo(current), prefix, yesNo(m.settings.AutoRemove), prefix, ready)
}

// writeMetabufMetrics sums the members' counts and picks the oldest and
// newest article across them in filing order.
func writeMetabufMetrics(out *strings.Builder, metabuf MetabufSettings, members []bufferMetrics, current string, currentErr error) {
	prefix := "storage metabuf " + metabuf.Name
	fmt.Fprintf(out, "%s members: %s\n", prefix, strings.Join(metabuf.Members, ", "))
	var count int64
	counted := true
	var oldest, newest articleResult
	for _, member := range members {
		count += member.count
		counted = counted && member.counted
		oldest = pickArticle(oldest, member.oldest, func(a, b int64) bool { return a < b })
		newest = pickArticle(newest, member.newest, func(a, b int64) bool { return a > b })
	}
	writeCount(out, prefix, count, counted)
	writeBufferArticle(out, prefix+" oldest", oldest)
	writeBufferArticle(out, prefix+" newest", newest)
	switch {
	case currentErr != nil:
		current = fmt.Sprintf("unknown (%v)", currentErr)
	case current == "":
		current = "none"
	}
	fmt.Fprintf(out, "%s current member: %s\n", prefix, current)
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

// writeHorizon reports the metabuf's ring horizon as a history ID, 0 while
// nothing has been overwritten, and the arrival time of that article while
// its history row exists.
func (m *Manager) writeHorizon(ctx context.Context, out *strings.Builder, metabuf string) {
	prefix := "storage metabuf " + metabuf
	horizon, err := m.history.MetabufHorizon(ctx, metabuf)
	if err != nil {
		unknown := fmt.Sprintf("unknown (%v)", err)
		fmt.Fprintf(out, "%s horizon: %s\n%s horizon arrived: %s\n", prefix, unknown, prefix, unknown)
		return
	}
	arrived := "none"
	if horizon != 0 {
		at, found, err := m.history.HistoryArrival(ctx, horizon)
		switch {
		case err != nil:
			arrived = fmt.Sprintf("unknown (%v)", err)
		case found:
			arrived = at.Format(time.RFC3339)
		}
	}
	fmt.Fprintf(out, "%s horizon: %d\n%s horizon arrived: %s\n", prefix, horizon, prefix, arrived)
}

func writeCount(out *strings.Builder, prefix string, count int64, counted bool) {
	if counted {
		fmt.Fprintf(out, "%s articles: %d\n", prefix, count)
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
func (m *Manager) oldestRetainedArticle(ctx context.Context, buffer *Buffer) (metadata.BufferArticle, bool, error) {
	var after int64
	for range oldestArticlePages {
		page, err := m.history.BufferArticlesAfter(ctx, buffer.ID(), after, oldestArticlePage)
		if err != nil || len(page) == 0 {
			return metadata.BufferArticle{}, false, err
		}
		if article, found, err := firstRetained(buffer, page); found || err != nil {
			return article, found, err
		}
		after = page[len(page)-1].HistoryID
	}
	return metadata.BufferArticle{}, false, fmt.Errorf("more than %d overwritten references", oldestArticlePage*oldestArticlePages)
}

// firstRetained holds the buffer's gate shared, like expiry, only to keep
// the buffer from being closed while it is read. Filings continue meanwhile.
func firstRetained(buffer *Buffer, page []metadata.BufferArticle) (metadata.BufferArticle, bool, error) {
	buffer.writers.RLock()
	defer buffer.writers.RUnlock()
	for _, article := range page {
		available, err := buffer.Available(article.Token)
		if err != nil || available {
			return article, available, err
		}
	}
	return metadata.BufferArticle{}, false, nil
}

func writeBufferArticle(out *strings.Builder, prefix string, result articleResult) {
	arrived, posted := "none", "none"
	switch {
	case result.err != nil:
		arrived = fmt.Sprintf("unknown (%v)", result.err)
		posted = arrived
	case result.found:
		arrived = result.article.ArrivedAt.Format(time.RFC3339)
		posted = result.article.PostedAt.Format(time.RFC3339)
	}
	fmt.Fprintf(out, "%s arrived: %s\n%s posted: %s\n", prefix, arrived, prefix, posted)
}
