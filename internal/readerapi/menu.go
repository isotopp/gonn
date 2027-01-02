package readerapi

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/threads"
	"github.com/isotopp/gonn/internal/userdb"
)

const (
	// maxMenu is the most articles a menu has.
	maxMenu = 5000
	// menuReaders is how many articles are read at once for a menu.
	menuReaders = 4
	// maxOlderLookups is the most Message-IDs that are looked up for a menu
	// to find the older articles of its threads.
	maxOlderLookups = 5000
)

// menu is the answer to GET /groups/{group}/menu.
type menu struct {
	Group string `json:"group"`
	// Through is the highest article number the menu takes into account.
	Through int64 `json:"through"`
	// OlderUnread counts the unread articles that the limit or the time
	// left out.
	OlderUnread int64 `json:"olderUnread"`
	// Hidden counts the threads that rules hid as a whole.
	Hidden int `json:"hidden"`
	// HiddenArticles are all unread articles that rules hid, in the form
	// that POST /marks takes. Finishing the group makes them read too.
	HiddenArticles [][2]int64   `json:"hiddenArticles"`
	Threads        []menuThread `json:"threads"`
}

type menuThread struct {
	// Root is the Message-ID of the article the thread began with, for a
	// rule about the thread.
	Root string `json:"root"`
	// Subject is that of the first of Articles.
	Subject string `json:"subject"`
	// StartMissing says that the thread began with an article that is not
	// among Articles.
	StartMissing bool `json:"startMissing,omitempty"`
	// Older counts the articles that those in Articles refer to and that
	// are in the group, but not among them.
	Older int `json:"older,omitempty"`
	// Why is that of the first of Articles that was selected by a rule or
	// as an answer, or that of the first one if all are hidden.
	Why      *reason       `json:"why,omitempty"`
	Articles []menuArticle `json:"articles"`
}

type menuArticle struct {
	Number int64     `json:"number"`
	From   string    `json:"from"`
	Date   time.Time `json:"date"`
	Lines  int       `json:"lines"`
	// Depth is the number of Articles above this one.
	Depth int `json:"depth"`
	// State is unread, selected, later, or with all=1 read.
	State string `json:"state"`
	// Hidden marks an article that is there only because of show=hidden.
	Hidden bool `json:"hidden,omitempty"`
	// Why is there if a rule hid or selected the article, or if it was
	// selected as an answer.
	Why *reason `json:"why,omitempty"`
}

// getMenu gives the unread threads of a group. It goes in these steps: the
// reader's marks and the group's numbers say which articles to show; their
// rows are read (readMenuRow); threads are made of them; the user's rules say
// what of them to select and to hide.
func (s *service) getMenu(c *call, _ none) (menu, error) {
	group, visible := c.View.Group(c.PathValue("group"))
	if !visible {
		return menu{}, errNotFound
	}
	options, err := parseMenuOptions(c.URL.RawQuery)
	if err != nil {
		return menu{}, err
	}
	ctx := c.Context()
	marks, err := c.DB.Marks(ctx, group.Name)
	if err != nil {
		return menu{}, err
	}
	rules, err := readRulebook(ctx, c.DB, group.Name)
	if err != nil {
		return menu{}, err
	}
	// Reading the articles takes a while and does not need it.
	c.DB.Return()
	numbers, err := group.Watermarks(ctx)
	if err != nil {
		return menu{}, err
	}
	entries, older, err := chooseEntries(ctx, group, numbers, marks.Read, options)
	if err != nil {
		return menu{}, err
	}
	rows, err := s.reading.menuRows(ctx, group, entries)
	if err != nil {
		return menu{}, err
	}
	rows = slices.DeleteFunc(rows, func(row numberedRow) bool {
		if !row.Date.Before(options.since) {
			return false
		}
		if !inRanges(marks.Read, row.number) {
			older++
		}
		return true
	})
	here, err := s.reading.findOlder(ctx, group, numbers.High, rows)
	if err != nil {
		return menu{}, err
	}
	list, hiddenThreads, hidden := menuThreads(rows, here, marks, rules, options.showHidden)
	return menu{
		Group: group.Name, Through: numbers.High, OlderUnread: older, Hidden: hiddenThreads, HiddenArticles: pairs(hidden), Threads: list,
	}, nil
}

// menuOptions are the options in the query of a menu.
type menuOptions struct {
	newest int
	since  time.Time
	all    bool
	// showHidden shows what the rules hide.
	showHidden bool
}

func parseMenuOptions(query string) (menuOptions, error) {
	options := menuOptions{newest: maxMenu}
	values, err := url.ParseQuery(query)
	if err != nil {
		return options, badRequest("The query is not valid.")
	}
	for name, given := range values {
		if len(given) > 1 {
			return options, badRequest(strconv.Quote(name) + " is there twice.")
		}
		switch value := given[0]; name {
		case "newest":
			if options.newest, err = strconv.Atoi(value); err != nil || options.newest < 1 || options.newest > maxMenu {
				return options, badRequest(fmt.Sprintf(`"newest" must be a number from 1 to %d.`, maxMenu))
			}
		case "since":
			if options.since, err = time.Parse(time.RFC3339, value); err != nil {
				return options, badRequest(`"since" must be a time such as 2026-12-16T08:00:00Z. A plus sign in it is written %2B.`)
			}
		case "all":
			if value != "1" {
				return options, badRequest(`"all" can only be 1.`)
			}
			options.all = true
		case "show":
			if value != "hidden" {
				return options, badRequest(`"show" can only be "hidden".`)
			}
			options.showHidden = true
		default:
			return options, badRequest("There is no option " + strconv.Quote(name) + ".")
		}
	}
	return options, nil
}

// chooseEntries returns the newest articles for a menu, in order, and the
// number of unread ones before them. Like the unread count of a group, that
// number includes articles that are missing, but it is zero if nothing was
// left out.
func chooseEntries(ctx context.Context, group reader.Group, numbers articles.GroupWatermarks, read []userdb.Range, options menuOptions) ([]articles.GroupArticle, int64, error) {
	if numbers.First == 0 {
		return nil, 0, nil
	}
	unread := unreadRanges(read, numbers.First, numbers.High)
	left := unread
	if options.all {
		left = []userdb.Range{{First: numbers.First, Last: numbers.High}}
	}
	var entries []articles.GroupArticle
	// Some numbers have no article, so a part as large as the limit may not
	// be enough. Each further part is larger, for groups with many gaps.
	for further := int64(128); len(left) > 0 && len(entries) < options.newest; further *= 2 {
		var part []userdb.Range
		left, part = cutNewest(left, max(int64(options.newest-len(entries)), further))
		found, err := listRanges(ctx, group, part)
		if err != nil {
			return nil, 0, err
		}
		entries = slices.Concat(found, entries)
	}
	surplus := max(len(entries)-options.newest, 0)
	if len(left) == 0 && surplus == 0 {
		return entries, 0, nil
	}
	entries = entries[surplus:]
	var older int64
	for _, r := range unread {
		older += max(min(r.Last, entries[0].Number-1)-r.First+1, 0)
	}
	return entries, older, nil
}

// unreadRanges returns the numbers from low to high that are not in read,
// whose ranges are in order.
func unreadRanges(read []userdb.Range, low, high int64) []userdb.Range {
	var unread []userdb.Range
	for _, r := range read {
		if last := min(r.First-1, high); last >= low {
			unread = append(unread, userdb.Range{First: low, Last: last})
		}
		low = max(low, r.Last+1)
	}
	if low <= high {
		unread = append(unread, userdb.Range{First: low, Last: high})
	}
	return unread
}

// cutNewest splits ranges in order into the highest count numbers and those
// before them.
func cutNewest(ranges []userdb.Range, count int64) (before, newest []userdb.Range) {
	for i := len(ranges) - 1; i >= 0; i-- {
		r := ranges[i]
		if size := r.Last - r.First + 1; size <= count {
			count -= size
			continue
		}
		if count == 0 {
			return ranges[:i+1], ranges[i+1:]
		}
		border := r.Last - count
		before = append(slices.Clone(ranges[:i]), userdb.Range{First: r.First, Last: border})
		newest = append([]userdb.Range{{First: border + 1, Last: r.Last}}, ranges[i+1:]...)
		return before, newest
	}
	return nil, ranges
}

// listRanges returns the articles of a group in some ranges. Ranges close to
// each other are listed in one go, since passing over an article costs less
// than another query.
func listRanges(ctx context.Context, group reader.Group, ranges []userdb.Range) ([]articles.GroupArticle, error) {
	const closeTo = 16
	var entries []articles.GroupArticle
	for len(ranges) > 0 {
		end := 1
		for end < len(ranges) && ranges[end].First-ranges[end-1].Last <= closeTo {
			end++
		}
		err := group.Walk(ctx, ranges[0].First, ranges[end-1].Last, func(entry articles.GroupArticle) error {
			if inRanges(ranges[:end], entry.Number) {
				entries = append(entries, entry)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		ranges = ranges[end:]
	}
	return entries, nil
}

// inRanges reports whether number is in ranges, which are in order.
func inRanges(ranges []userdb.Range, number int64) bool {
	i, _ := slices.BinarySearchFunc(ranges, number, func(r userdb.Range, number int64) int {
		return cmp.Compare(r.Last, number)
	})
	return i < len(ranges) && ranges[i].First <= number
}

// numberedRow is a row with the article's number in the group.
type numberedRow struct {
	menuRow
	number int64
}

// menuRows reads the rows of the entries, without those that have gone.
func (w menuWork) menuRows(ctx context.Context, group reader.Group, entries []articles.GroupArticle) ([]numberedRow, error) {
	rows := make([]numberedRow, len(entries))
	err := w.inParallel(ctx, len(entries), func(ctx context.Context, i int) error {
		row, err := readMenuRow(ctx, group, entries[i])
		if errors.Is(err, reader.ErrNoArticle) {
			return nil
		}
		rows[i] = numberedRow{row, entries[i].Number}
		return err
	})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(row numberedRow) bool { return row.number == 0 }), nil
}

// findOlder returns which of the articles that the rows refer to, but that
// are not among them, are in the group. They are looked up and not read.
// Near relatives come first, if there are too many.
func (w menuWork) findOlder(ctx context.Context, group reader.Group, through int64, rows []numberedRow) (map[string]bool, error) {
	known := make(map[string]bool, 2*len(rows))
	for _, row := range rows {
		known[row.MessageID] = true
	}
	var ids []string
	for back, more := 1, true; more; back++ {
		more = false
		for _, row := range slices.Backward(rows) {
			if back > len(row.References) {
				continue
			}
			more = true
			if id := row.References[len(row.References)-back]; !known[id] {
				known[id] = true
				ids = append(ids, id)
			}
		}
	}
	ids = ids[:min(len(ids), maxOlderLookups)]
	found := make([]bool, len(ids))
	err := w.inParallel(ctx, len(ids), func(ctx context.Context, i int) error {
		number, ok, err := group.Number(ctx, ids[i])
		found[i] = ok && number <= through
		return err
	})
	if err != nil {
		return nil, err
	}
	here := make(map[string]bool)
	for i, id := range ids {
		if found[i] {
			here[id] = true
		}
	}
	return here, nil
}

// menuThreads sorts the rows into threads, and applies the rules. here has
// the Message-IDs of the older articles in the group. It also returns the
// number of threads that are hidden as a whole, and the numbers of the hidden
// articles that are unread.
//
// The rules come after the threads, since a rule for a thread needs all of
// it, and what is left of a thread keeps its order.
func menuThreads(rows []numberedRow, here map[string]bool, marks userdb.Marks, rules *rulebook, showHidden bool) (list []menuThread, hiddenThreads int, hidden []int64) {
	given := make([]threads.Article, len(rows))
	byNumber := make(map[int64]*menuRow, len(rows))
	for i := range rows {
		row := &rows[i]
		byNumber[row.number] = &row.menuRow
		given[i] = threads.Article{
			Number: row.number, MessageID: row.MessageID, References: strings.Join(row.References, " "), Subject: row.Subject, Date: row.Date,
		}
	}
	marked := markedStates(marks)
	list = []menuThread{}
	resort := false // The oldest article of a thread may be gone from it.
	for _, thread := range threads.Build(given) {
		first := byNumber[thread.Articles[0].Number]
		ofThread := rules.ofThread(thread, first)
		articles := make([]menuArticle, len(thread.Articles))
		missing := make(map[string]bool) // Hidden ones that are not shown.
		var why *reason
		allHidden := true
		for i, entry := range thread.Articles {
			row := byNumber[entry.Number]
			state := stateOf(marks.Read, marked, entry.Number)
			article := menuArticle{Number: entry.Number, From: row.From, Date: row.Date, Lines: row.Lines, Depth: entry.Depth}
			article.State, article.Hidden, article.Why = rules.judge(row, ofThread, state)
			articles[i] = article
			if !article.Hidden {
				allHidden = false
				if why == nil {
					why = article.Why
				}
				continue
			}
			if state != "read" {
				hidden = append(hidden, entry.Number)
			}
			if !showHidden {
				missing[row.MessageID] = true
			}
		}
		if allHidden {
			hiddenThreads++
			if !showHidden {
				continue
			}
			why = articles[0].Why
		}
		if len(missing) > 0 {
			articles = dropHidden(articles)
			resort = true
		}
		first = byNumber[articles[0].Number]
		shown := menuThread{
			Root: cmp.Or(thread.Root, first.MessageID), Subject: first.Subject,
			StartMissing: thread.Root != "" && thread.Root != first.MessageID, Why: why, Articles: articles,
		}
		counted := make(map[string]bool)
		for _, article := range articles {
			for _, id := range byNumber[article.Number].References {
				if (here[id] || missing[id]) && !counted[id] {
					counted[id] = true
					shown.Older++
				}
			}
		}
		list = append(list, shown)
	}
	if resort {
		sortThreads(list)
	}
	return list, hiddenThreads, hidden
}

// markedStates returns the marks of a group by article number.
func markedStates(marks userdb.Marks) map[int64]string {
	marked := make(map[int64]string, len(marks.Marked))
	for _, mark := range marks.Marked {
		marked[mark.Number] = string(mark.State)
	}
	return marked
}

// stateOf returns the state of an article that the user's marks say, before
// any rule.
func stateOf(read []userdb.Range, marked map[int64]string, number int64) string {
	if inRanges(read, number) {
		return "read"
	}
	return cmp.Or(marked[number], "unread")
}

// dropHidden takes the hidden articles out of those of a thread, which are in
// reading order, and counts the depth of the others anew.
func dropHidden(articles []menuArticle) []menuArticle {
	var shown []menuArticle
	var above []int // By depth, how many articles are shown down to there.
	for _, article := range articles {
		above = above[:article.Depth]
		depth := 0
		if len(above) > 0 {
			depth = above[len(above)-1]
		}
		if article.Hidden {
			above = append(above, depth)
			continue
		}
		above = append(above, depth+1)
		article.Depth = depth
		shown = append(shown, article)
	}
	return shown
}

// sortThreads puts threads in the order of their oldest articles.
func sortThreads(list []menuThread) {
	older := func(a, b menuArticle) int {
		return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(a.Number, b.Number))
	}
	oldest := make(map[int64]menuArticle, len(list)) // By a thread's first article.
	for _, thread := range list {
		oldest[thread.Articles[0].Number] = slices.MinFunc(thread.Articles, older)
	}
	slices.SortFunc(list, func(a, b menuThread) int {
		return older(oldest[a.Articles[0].Number], oldest[b.Articles[0].Number])
	})
}

// pairs returns article numbers as ranges for an answer.
func pairs(numbers []int64) [][2]int64 {
	list := [][2]int64{}
	for _, r := range toRanges(numbers) {
		list = append(list, [2]int64{r.First, r.Last})
	}
	return list
}

// menuWork has a place for each article that is read at this moment for any
// menu. The places leave half of the processors to the feeds, however many
// menus are asked for. Menus take turns for each article, so a small one does
// not wait for large ones to end.
type menuWork chan struct{}

func newMenuWork() menuWork {
	return make(menuWork, max(1, runtime.GOMAXPROCS(0)/2))
}

// inParallel calls do for 0 to n-1, menuReaders at a time, each with a place.
// It stops at the first error, which it returns, and at the end of ctx.
func (w menuWork) inParallel(ctx context.Context, n int, do func(ctx context.Context, i int) error) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var next atomic.Int64
	var running sync.WaitGroup
	for range min(menuReaders, n) {
		running.Go(func() {
			// net/http catches a panic only in the request's own goroutine.
			// What strangers wrote must not end the daemon from here.
			defer func() {
				if cause := recover(); cause != nil {
					stop(fmt.Errorf("panic: %v\n%s", cause, debug.Stack()))
				}
			}()
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				select {
				case w <- struct{}{}:
				case <-ctx.Done():
					return
				}
				func() {
					defer func() { <-w }() // Also when do panics.
					if err := do(ctx, i); err != nil {
						stop(err)
					}
				}()
			}
		})
	}
	running.Wait()
	return context.Cause(ctx)
}
