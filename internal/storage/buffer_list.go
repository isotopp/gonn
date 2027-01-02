package storage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/sitefile"
)

// BufferList is the reply of storage buffer list: the metabufs with their
// members in configuration order, and every member buffer. A buffer
// belongs to at most one metabuf, so Buffers lists each once.
type BufferList struct {
	Metabufs []ListedMetabuf `json:"metabufs"`
	Buffers  []ListedBuffer  `json:"buffers"`
}

// ListedMetabuf is a metabuf in buffer list: its name and its member
// buffers in order.
type ListedMetabuf struct {
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

// ListedBuffer is a buffer in buffer list. State is active or retired;
// AutoRemove and ReadyForRemoval are only ever true for a retired buffer.
type ListedBuffer struct {
	Name             string `json:"name"`
	Metabuf          string `json:"metabuf"`
	CapacityBytes    int64  `json:"capacity_bytes"`
	State            string `json:"state"`
	AutoRemove       bool   `json:"auto_remove"`
	ReadyForRemoval  bool   `json:"ready_for_removal"`
	RetainedArticles int    `json:"retained_articles"`
}

// Text is the tab-separated table of buffer list: one row per member
// buffer, grouped by metabuf, and a row of dashes for a metabuf without
// members.
func (l BufferList) Text() string {
	buffers := make(map[string]ListedBuffer, len(l.Buffers))
	for _, buffer := range l.Buffers {
		buffers[buffer.Name] = buffer
	}
	var out strings.Builder
	fmt.Fprintln(&out, "Metabuf\tMember\tCapacity\tWrite state\tRetained articles")
	for _, metabuf := range l.Metabufs {
		if len(metabuf.Members) == 0 {
			fmt.Fprintf(&out, "%s\t-\t-\t-\t-\n", metabuf.Name)
		}
		for _, name := range metabuf.Members {
			buffer := buffers[name]
			fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%d\n", metabuf.Name, name, sitefile.FormatCapacity(buffer.CapacityBytes),
				buffer.WriteState(), buffer.RetainedArticles)
		}
	}
	return out.String()
}

// WriteState is the Write state column: active, or retired with its
// automatic-removal mark and its readiness for removal.
func (b ListedBuffer) WriteState() string {
	if b.State != "retired" {
		return b.State
	}
	state := b.State
	if b.AutoRemove {
		state += ", auto-remove"
	}
	if b.ReadyForRemoval {
		state += ", ready for removal"
	}
	return state
}

// RetainedArticles is the reply of storage buffer list <name>: the
// articles the buffer retains, with their posting cutoff.
type RetainedArticles struct {
	Buffer   string            `json:"buffer"`
	Articles []RetainedArticle `json:"articles"`
}

// RetainedArticle is an article a buffer retains. PostingCutoff is its
// posting time plus the history window.
type RetainedArticle struct {
	MessageID     string    `json:"message_id"`
	Posted        time.Time `json:"posted"`
	PostingCutoff time.Time `json:"posting_cutoff"`
}

// Text is the tab-separated table of the retained articles.
func (r RetainedArticles) Text() string {
	var out strings.Builder
	fmt.Fprintln(&out, "Message-ID\tPosted\tPosting cutoff")
	for _, article := range r.Articles {
		fmt.Fprintf(&out, "%s\t%s\t%s\n", article.MessageID, article.Posted.Format(time.RFC3339), article.PostingCutoff.Format(time.RFC3339))
	}
	return out.String()
}

// ListBuffers lists the metabufs and their member buffers with their
// capacity, write state and count of retained articles. It reads every record
// and can take long, so it holds no lock. If a buffer is removed meanwhile, it
// may return an error.
func (m *Manager) ListBuffers(ctx context.Context) (BufferList, error) {
	active := m.Active()
	cfg := active.Config
	list := BufferList{Metabufs: []ListedMetabuf{}, Buffers: []ListedBuffer{}}
	for _, metabuf := range cfg.Metabufs {
		list.Metabufs = append(list.Metabufs, ListedMetabuf{Name: metabuf.Name, Members: append([]string{}, metabuf.Members...)})
		for _, name := range metabuf.Members {
			buffer := active.Buffers[name]
			count, err := m.visitRetained(ctx, buffer, nil, nil)
			if err != nil {
				return BufferList{}, err
			}
			listed, err := m.listedBuffer(ctx, cfg.Buffers[bufferIndex(cfg.Buffers, name)], buffer)
			if err != nil {
				return BufferList{}, err
			}
			listed.Name, listed.Metabuf, listed.RetainedArticles = name, metabuf.Name, count
			list.Buffers = append(list.Buffers, listed)
		}
	}
	return list, nil
}

// listedBuffer is a member's capacity and write state in buffer list:
// active, or retired with its automatic-removal mark and whether no
// article references it any longer, so it is ready for removal.
func (m *Manager) listedBuffer(ctx context.Context, settings BufferSettings, buffer *Buffer) (ListedBuffer, error) {
	listed := ListedBuffer{CapacityBytes: buffer.Size(), State: "active"}
	if !settings.Retired {
		return listed, nil
	}
	listed.State, listed.AutoRemove = "retired", settings.AutoRemove
	readiness, err := m.removalReadiness(ctx, true, buffer)
	if err != nil {
		return ListedBuffer{}, err
	}
	listed.ReadyForRemoval = readiness.ready()
	return listed, nil
}

// ListRetained lists the articles the buffer name retains with their
// posting cutoff, which is the posting time plus historyWindow.
func (m *Manager) ListRetained(ctx context.Context, name string, historyWindow time.Duration) (RetainedArticles, error) {
	buffer, err := m.findBuffer([]string{name})
	if err != nil {
		return RetainedArticles{}, err
	}
	retained := RetainedArticles{Buffer: name, Articles: []RetainedArticle{}}
	_, err = m.visitRetained(ctx, buffer, func(ref articles.BufferReference) {
		retained.Articles = append(retained.Articles, RetainedArticle{
			MessageID: ref.MessageID, Posted: ref.PostedAt, PostingCutoff: ref.PostedAt.Add(historyWindow),
		})
	}, nil)
	if err != nil {
		return RetainedArticles{}, err
	}
	return retained, nil
}
