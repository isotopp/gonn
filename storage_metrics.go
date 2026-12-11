package main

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

// storageMetricsInterval is how often the background refresher recounts
// the references to each cycbuff for gonn stats.
const storageMetricsInterval = time.Minute

// oldestArticlePage and oldestArticlePages bound the search for the oldest
// article whose record is still in the spool. The wrap sweep clears
// overwritten references within seconds, so the search normally stops at
// the first reference.
const (
	oldestArticlePage  = 64
	oldestArticlePages = 16
)

// storageReferenceCounts caches each cycbuff's reference count by buffer
// incarnation. A buffer that has not been counted yet has no entry.
type storageReferenceCounts struct {
	mu     sync.Mutex
	counts map[[16]byte]int64
}

func (c *storageReferenceCounts) get(id [16]byte) (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	count, ok := c.counts[id]
	return count, ok
}

// watchStorageReferences counts each buffer's references at start and then
// once per interval. Each count is its own short read, so no WAL snapshot
// spans the whole pass, and filing is never blocked.
func (s *controlServer) watchStorageReferences(ctx context.Context, interval time.Duration) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := s.countStorageReferences(ctx); err != nil && ctx.Err() == nil {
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

func (s *controlServer) countStorageReferences(ctx context.Context) error {
	s.mu.Lock()
	active := s.storage.active
	s.mu.Unlock()
	counts := make(map[[16]byte]int64, len(active.buffers))
	var failed error
	for _, buffer := range active.buffers {
		count, err := s.admission.history.CountBufferReferences(ctx, buffer.ID())
		if err != nil {
			failed = err
			continue
		}
		counts[buffer.ID()] = count
	}
	cache := &s.storageCounts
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

// storageText reports the storage section of gonn stats as stable
// "name: value" lines. Each metabuf, in configuration order, has a block of
// "storage metabuf <name> ..." lines followed by a block of
// "storage <cycbuff> ..." lines for each member in member order. Cycbuffs
// that no metabuf lists follow, sorted by name. The figures are
// approximate: the article count is the cached number of references, and
// the oldest article is the oldest reference whose record is still in the
// spool. Nothing here takes a lock that filing needs: the current member
// is read from the recorded turn, not from the rotation.
func (s *controlServer) storageText(ctx context.Context) string {
	s.mu.Lock()
	active := s.storage.active
	s.mu.Unlock()

	var out strings.Builder
	listed := make(map[string]bool)
	for _, metabuf := range active.config.Metabufs {
		var members []bufferMetrics
		for _, member := range metabuf.Members {
			listed[member] = true
			if metrics, ok := s.bufferMetrics(ctx, active, member); ok {
				members = append(members, metrics)
			}
		}
		current, err := s.currentMember(ctx, active, metabuf.Name)
		writeMetabufMetrics(&out, metabuf, members, current, err)
		s.writeHorizon(ctx, &out, metabuf.Name)
		for _, member := range members {
			member.write(&out, err == nil && member.name == current)
		}
	}
	var others []string
	for _, entry := range active.config.Buffers {
		if !listed[entry.Name] {
			others = append(others, entry.Name)
		}
	}
	slices.Sort(others)
	for _, name := range others {
		if metrics, ok := s.bufferMetrics(ctx, active, name); ok {
			metrics.write(&out, false)
		}
	}
	return out.String()
}

// bufferMetrics holds the figures of one cycbuff for gonn stats.
type bufferMetrics struct {
	name     string
	settings storageBufferSettings
	buffer   *storageBuffer
	count    int64
	counted  bool
	oldest   articleResult
	newest   articleResult
	// referenced tells a retired cycbuff that is ready for removal from
	// one that still has references. It is not looked up for an active
	// cycbuff, which is never ready.
	referenced    bool
	referencedErr error
}

type articleResult struct {
	article metadata.BufferArticle
	found   bool
	err     error
}

func (s *controlServer) bufferMetrics(ctx context.Context, active activeStorage, name string) (bufferMetrics, bool) {
	index := bufferIndex(active.config.Buffers, name)
	buffer := active.buffers[name]
	if index < 0 || buffer == nil {
		return bufferMetrics{}, false
	}
	m := bufferMetrics{name: name, settings: active.config.Buffers[index], buffer: buffer}
	m.count, m.counted = s.storageCounts.get(buffer.ID())
	m.oldest.article, m.oldest.found, m.oldest.err = s.oldestRetainedArticle(ctx, buffer)
	m.newest.article, m.newest.found, m.newest.err = s.admission.history.NewestBufferArticle(ctx, buffer.ID())
	if m.settings.Retired {
		m.referenced, m.referencedErr = s.admission.history.HasBufferReferences(ctx, buffer.ID())
	}
	return m, true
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
	ready := yesNo(m.settings.Retired && !m.referenced)
	if m.referencedErr != nil {
		ready = fmt.Sprintf("unknown (%v)", m.referencedErr)
	}
	fmt.Fprintf(out, "%s current: %s\n%s auto-remove: %s\n%s ready for removal: %s\n",
		prefix, yesNo(current), prefix, yesNo(m.settings.AutoRemove), prefix, ready)
}

// writeMetabufMetrics sums the members' counts and picks the oldest and
// newest article across them in filing order.
func writeMetabufMetrics(out *strings.Builder, metabuf storageMetabufSettings, members []bufferMetrics, current string, currentErr error) {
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
// the recorded turn and this snapshot, without the rotation's turn lock. It
// follows the rotation's rules: a recorded member that is no longer active
// is followed by the next active member, and a metabuf without a valid
// record starts with its first active member. It returns "" when the
// metabuf has no active member.
func (s *controlServer) currentMember(ctx context.Context, active activeStorage, metabuf string) (string, error) {
	members := active.activeMembers(metabuf)
	if len(members) == 0 {
		return "", nil
	}
	turn, found, err := s.admission.history.MetabufTurn(ctx, metabuf)
	switch {
	case err != nil:
		return "", err
	case !found:
		return members[0], nil
	case slices.Contains(members, turn.Member):
		if !validTurnEnd(active.buffers[turn.Member], turn.End) {
			return members[0], nil
		}
		return turn.Member, nil
	}
	return active.memberAfter(metabuf, members, turn.Member), nil
}

// writeHorizon reports the metabuf's ring horizon as a history ID, 0 while
// nothing has been overwritten, and the arrival time of that article while
// its history row exists.
func (s *controlServer) writeHorizon(ctx context.Context, out *strings.Builder, metabuf string) {
	prefix := "storage metabuf " + metabuf
	horizon, err := s.admission.history.MetabufHorizon(ctx, metabuf)
	if err != nil {
		unknown := fmt.Sprintf("unknown (%v)", err)
		fmt.Fprintf(out, "%s horizon: %s\n%s horizon arrived: %s\n", prefix, unknown, prefix, unknown)
		return
	}
	arrived := "none"
	if horizon != 0 {
		at, found, err := s.admission.history.HistoryArrival(ctx, horizon)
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
func (s *controlServer) oldestRetainedArticle(ctx context.Context, buffer *storageBuffer) (metadata.BufferArticle, bool, error) {
	var after int64
	for range oldestArticlePages {
		page, err := s.admission.history.BufferArticlesAfter(ctx, buffer.ID(), after, oldestArticlePage)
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
func firstRetained(buffer *storageBuffer, page []metadata.BufferArticle) (metadata.BufferArticle, bool, error) {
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
