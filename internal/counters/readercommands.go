package counters

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/latency"
)

// ReaderCommand is a group of commands of newsreaders.
type ReaderCommand uint8

const (
	// ReaderArticle is ARTICLE, HEAD, BODY and STAT.
	ReaderArticle ReaderCommand = iota
	// ReaderOverview is OVER, XOVER, HDR and XHDR.
	ReaderOverview
	// ReaderSearch is XPAT.
	ReaderSearch
	// ReaderList is LIST with all its keywords.
	ReaderList
	// ReaderGroup is GROUP, LISTGROUP, NEXT and LAST.
	ReaderGroup
	// ReaderNews is NEWNEWS and NEWGROUPS.
	ReaderNews
	// ReaderPost is POST.
	ReaderPost
	// ReaderOther is all the rest, also words that are no command.
	ReaderOther
	readerCommands
)

// ReaderCommands lists the groups in the order they are reported.
var ReaderCommands = [readerCommands]ReaderCommand{
	ReaderArticle, ReaderOverview, ReaderSearch, ReaderList, ReaderGroup, ReaderNews, ReaderPost, ReaderOther,
}

// String is the label of the group.
func (c ReaderCommand) String() string {
	return [readerCommands]string{"article", "overview", "search", "list", "group", "news", "post", "other"}[c]
}

// Timed reports whether the group has a histogram: those that a newsreader waits for.
// Posts have one of their own.
func (c ReaderCommand) Timed() bool { return c <= ReaderList }

// ReaderResult is what became of a command.
type ReaderResult uint8

const (
	// ReaderOK is an answer, also that there is no such article, or that the command is
	// wrong.
	ReaderOK ReaderResult = iota
	// ReaderBusy is a search or a long range that waited too long for others.
	ReaderBusy
	// ReaderFailed is a command that gonn could not answer.
	ReaderFailed
	// ReaderAborted is a command whose connection ended before the whole answer.
	ReaderAborted
	readerResults
)

// ReaderResults lists the results in the order they are reported.
var ReaderResults = [readerResults]ReaderResult{ReaderOK, ReaderBusy, ReaderFailed, ReaderAborted}

// String is the label of the result.
func (r ReaderResult) String() string {
	return [readerResults]string{"ok", "busy", "failed", "aborted"}[r]
}

// ReaderCommandCounts counts the commands of newsreaders since the start. The zero value
// is ready to use.
type ReaderCommandCounts struct {
	results   [readerCommands][readerResults]atomic.Int64
	durations [readerCommands]latency.Histogram
}

// Record counts a command. took is kept for a ReaderOK only: a refusal takes next to none
// or a fixed time.
func (c *ReaderCommandCounts) Record(command ReaderCommand, result ReaderResult, took time.Duration) {
	c.results[command][result].Add(1)
	if result == ReaderOK && command.Timed() {
		c.durations[command].Observe(took)
	}
}

// Snapshot reads the counters, indexed by ReaderCommand.
func (c *ReaderCommandCounts) Snapshot() (all [readerCommands]ReaderCommandSnapshot) {
	for i := range all {
		for result := range c.results[i] {
			all[i].Results[result] = c.results[i][result].Load()
		}
		all[i].Duration = c.durations[i].Snapshot()
	}
	return all
}

// ReaderCommandSnapshot is one group of commands: the counts by ReaderResult, and the
// time of those answered, if the group is Timed.
type ReaderCommandSnapshot struct {
	Results  [readerResults]int64
	Duration latency.Snapshot
}

// ByName counts something for each of a few names, which come from the configuration and
// never from a client. The zero value is ready to use.
type ByName struct {
	mu     sync.Mutex
	counts map[string]int64
}

// Add counts one for name.
func (c *ByName) Add(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counts == nil {
		c.counts = map[string]int64{}
	}
	c.counts[name]++
}

// Of returns the count of name.
func (c *ByName) Of(name string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[name]
}

// InboundPeer is a peer that feeds this site. Aborted counts the articles whose transfer
// it broke off.
type InboundPeer struct {
	Name    string
	Aborted int64
}
