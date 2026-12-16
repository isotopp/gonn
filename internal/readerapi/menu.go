package readerapi

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gonn/internal/articles"
	"gonn/internal/reader"
	"gonn/internal/threads"
	"gonn/internal/userdb"
)

const (
	// maxMenu is the most articles a menu has.
	maxMenu = 5000
	// menuReaders is how many articles are read at once for a menu. The
	// metadata database has as many connections for readers.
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
	OlderUnread int64        `json:"olderUnread"`
	Threads     []menuThread `json:"threads"`
}

type menuThread struct {
	// Subject is that of the first of Articles.
	Subject string `json:"subject"`
	// StartMissing says that the thread began with an article that is not
	// among Articles.
	StartMissing bool `json:"startMissing,omitempty"`
	// Older counts the articles that those in Articles refer to and that
	// are in the group, but not among them.
	Older    int           `json:"older,omitempty"`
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
}

// getMenu gives the unread threads of a group. It goes in these steps: the
// reader's marks and the group's numbers say which articles to show; their
// rows are read (readMenuRow); threads are made of them. Rules of the user
// that hide or select belong between the last two.
func (s *service) getMenu(c *call, _ none) (any, error) {
	group, visible := c.View.Group(c.PathValue("group"))
	if !visible {
		return nil, errNotFound
	}
	options, err := parseMenuOptions(c.URL.RawQuery)
	if err != nil {
		return nil, err
	}
	ctx := c.Context()
	marks, err := c.DB.Marks(ctx, group.Name)
	if err != nil {
		return nil, err
	}
	// Reading the articles takes a while and does not need it.
	c.DB.Return()
	numbers, err := group.Watermarks(ctx)
	if err != nil {
		return nil, err
	}
	entries, older, err := chooseEntries(ctx, group, numbers, marks.Read, options)
	if err != nil {
		return nil, err
	}
	rows, err := readMenuRows(ctx, group, entries)
	if err != nil {
		return nil, err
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
	here, err := findOlder(ctx, group, numbers.High, rows)
	if err != nil {
		return nil, err
	}
	return menu{
		Group: group.Name, Through: numbers.High, OlderUnread: older, Threads: menuThreads(rows, here, marks),
	}, nil
}

// menuOptions are the options in the query of a menu.
type menuOptions struct {
	newest int
	since  time.Time
	all    bool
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

// readMenuRows reads the rows of the entries, without those that have gone.
func readMenuRows(ctx context.Context, group reader.Group, entries []articles.GroupArticle) ([]numberedRow, error) {
	rows := make([]numberedRow, len(entries))
	err := inParallel(ctx, len(entries), func(ctx context.Context, i int) error {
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
func findOlder(ctx context.Context, group reader.Group, through int64, rows []numberedRow) (map[string]bool, error) {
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
	err := inParallel(ctx, len(ids), func(ctx context.Context, i int) error {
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

// menuThreads sorts the rows into threads. here has the Message-IDs of the
// older articles in the group.
func menuThreads(rows []numberedRow, here map[string]bool, marks userdb.Marks) []menuThread {
	given := make([]threads.Article, len(rows))
	byNumber := make(map[int64]*menuRow, len(rows))
	for i := range rows {
		row := &rows[i]
		byNumber[row.number] = &row.menuRow
		given[i] = threads.Article{
			Number: row.number, MessageID: row.MessageID, References: strings.Join(row.References, " "), Subject: row.Subject, Date: row.Date,
		}
	}
	marked := make(map[int64]string, len(marks.Marked))
	for _, mark := range marks.Marked {
		marked[mark.Number] = string(mark.State)
	}
	built := threads.Build(given)
	list := make([]menuThread, len(built))
	for i, thread := range built {
		first := byNumber[thread.Articles[0].Number]
		shown := menuThread{
			Subject:      first.Subject,
			StartMissing: thread.Root != "" && thread.Root != first.MessageID,
			Articles:     make([]menuArticle, len(thread.Articles)),
		}
		counted := make(map[string]bool)
		for j, entry := range thread.Articles {
			row := byNumber[entry.Number]
			state := marked[entry.Number]
			if inRanges(marks.Read, entry.Number) {
				state = "read"
			} else if state == "" {
				state = "unread"
			}
			shown.Articles[j] = menuArticle{
				Number: entry.Number, From: row.From, Date: row.Date, Lines: row.Lines, Depth: entry.Depth, State: state,
			}
			for _, id := range row.References {
				if here[id] && !counted[id] {
					counted[id] = true
					shown.Older++
				}
			}
		}
		list[i] = shown
	}
	return list
}

// inParallel calls do for 0 to n-1, menuReaders at a time. It stops at the
// first error, which it returns, and at the end of ctx.
func inParallel(ctx context.Context, n int, do func(ctx context.Context, i int) error) error {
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
				if err := do(ctx, i); err != nil {
					stop(err)
				}
			}
		})
	}
	running.Wait()
	return context.Cause(ctx)
}
