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

// storageText reports each cycbuff as stable "storage <name> ...: value"
// lines. The figures are approximate: the article count is the cached
// number of references, and the oldest article is the oldest reference
// whose record is still in the spool.
func (s *controlServer) storageText(ctx context.Context) string {
	s.mu.Lock()
	active := s.storage.active
	s.mu.Unlock()
	settings := slices.Clone(active.config.Buffers)
	slices.SortFunc(settings, func(a, b storageBufferSettings) int { return strings.Compare(a.Name, b.Name) })

	var out strings.Builder
	for _, entry := range settings {
		buffer := active.buffers[entry.Name]
		if buffer == nil {
			continue
		}
		prefix := "storage " + entry.Name
		state := "active"
		if entry.Retired {
			state = "retired"
		}
		used, capacity := buffer.Fill()
		fmt.Fprintf(&out, "%s state: %s\n%s capacity bytes: %d\n%s fill: %.1f%%\n",
			prefix, state, prefix, buffer.Size(), prefix, 100*float64(used)/float64(capacity))
		if count, ok := s.storageCounts.get(buffer.ID()); ok {
			fmt.Fprintf(&out, "%s articles: %d\n", prefix, count)
		} else {
			fmt.Fprintf(&out, "%s articles: pending\n", prefix)
		}
		oldest, found, err := s.oldestRetainedArticle(ctx, buffer)
		writeBufferArticle(&out, prefix+" oldest", oldest, found, err)
		newest, found, err := s.admission.history.NewestBufferArticle(ctx, buffer.ID())
		writeBufferArticle(&out, prefix+" newest", newest, found, err)
	}
	return out.String()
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

func writeBufferArticle(out *strings.Builder, prefix string, article metadata.BufferArticle, found bool, err error) {
	arrived, posted := "none", "none"
	switch {
	case err != nil:
		arrived = fmt.Sprintf("unknown (%v)", err)
		posted = arrived
	case found:
		arrived = article.ArrivedAt.Format(time.RFC3339)
		posted = article.PostedAt.Format(time.RFC3339)
	}
	fmt.Fprintf(out, "%s arrived: %s\n%s posted: %s\n", prefix, arrived, prefix, posted)
}
