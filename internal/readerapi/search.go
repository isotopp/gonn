package readerapi

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/searchlimit"
	"github.com/isotopp/gonn/internal/userdb"
)

// The limits of GET /search.
const (
	// searchPage is how many hits a page has without the option count, and
	// maxSearchPage with it.
	searchPage    = 50
	maxSearchPage = 100
	// maxSearchText is the most bytes of the words for a subject or an author,
	// and maxSearchWords how many there are of both.
	maxSearchText  = 500
	maxSearchWords = 20
	// maxHitsLookedUp and maxSearchBatch are how many hits are looked up for a
	// page, in all and at a time. Many can be of articles that have gone.
	maxHitsLookedUp = 5000
	maxSearchBatch  = 500
	// maxArticlesSearched is how many articles are read for a page if there is
	// no header file. It takes about a second.
	maxArticlesSearched = 50_000
	// searchTime is how long gonn goes on for a page that is not full. What it
	// has begun by then comes to its end.
	searchTime = 10 * time.Second
	// allUnreadable is how many articles read at a time must be unreadable,
	// and none readable, for gonn to blame the storage and not the articles.
	allUnreadable = 10
)

var (
	errSearchesBusy = &apiError{code: codeBusy, text: "Too many searches are running. Try again.", retryAfter: 1}
	errGroupNeeded  = &apiError{code: codeGroupNeeded, text: "At the moment only one group at a time can be searched. Name one."}
)

// searchAnswer is the answer to GET /search.
type searchAnswer struct {
	Hits []searchHit `json:"hits"`
	// Next is the option page for the next page, or null after the last one.
	Next *string `json:"next"`
	// OnlyGroup is the group whose articles were read because there is no
	// complete header file.
	OnlyGroup string `json:"onlyGroup,omitempty"`
}

// searchHit is an article in the answer to GET /search. It shows the same as a
// menu does.
type searchHit struct {
	// Group and Number are for opening the article, and State is that there.
	Group     string        `json:"group"`
	Number    int64         `json:"number"`
	Groups    []groupNumber `json:"groups"`
	MessageID string        `json:"messageId"`
	Subject   string        `json:"subject"`
	From      string        `json:"from"`
	Date      time.Time     `json:"date"`
	Lines     int           `json:"lines"`
	State     string        `json:"state"`
}

// foundArticle is an article that a search or a thread has.
type foundArticle struct {
	menuRow
	// groups are those that the account may see.
	groups []articles.GroupMembership
}

func newFoundArticle(found reader.Article) *foundArticle {
	return &foundArticle{newMenuRow(found), found.Groups}
}

// getSearch finds articles by subject and author in the groups that the account
// may see, the last filed first. It asks the header file and looks each hit up,
// or without that file reads the articles of one group.
func (s *service) getSearch(c *call, _ none) (searchAnswer, error) {
	c.DB.Return() // Searching takes a while and does not need it.
	options, err := c.searchOptions()
	if err != nil {
		return searchAnswer{}, err
	}
	covered := make(map[string]bool)
	for group := range c.View.Groups() {
		if options.groups.Match(group.Name) {
			covered[group.Name] = true
		}
	}
	answer := searchAnswer{Hits: []searchHit{}}
	if len(covered) == 0 {
		return answer, nil
	}
	end, err := s.beginSearch(c)
	if err != nil {
		return answer, err
	}
	defer end()

	page, err := s.searchPage(c, options, covered)
	if err != nil {
		return answer, err
	}
	answer.OnlyGroup = page.onlyGroup
	if page.next != nil {
		next := c.seal(*page.next)
		answer.Next = &next
	}
	if len(page.found) == 0 {
		return answer, nil
	}
	shelf, err := s.openStates(c)
	if err != nil {
		return answer, err
	}
	defer shelf.db.Return()
	for _, found := range page.found {
		place, state, err := shelf.place(c.Context(), found.groups, func(group string) bool { return covered[group] })
		if err != nil {
			return answer, err
		}
		answer.Hits = append(answer.Hits, searchHit{
			Group: place.Group, Number: place.Number, Groups: groupNumbers(found.groups), MessageID: found.MessageID,
			Subject: found.Subject, From: found.From, Date: found.Date, Lines: found.Lines, State: state,
		})
	}
	return answer, nil
}

// beginSearch waits until the account may search, as XPAT does. The caller calls
// end after the search.
func (s *service) beginSearch(c *call) (end func(), err error) {
	search, err := s.readers.Searches().Begin(c.Context(), searchlimit.Web, c.Identity.AccountID())
	if errors.Is(err, searchlimit.ErrTooMany) {
		return nil, errSearchesBusy
	}
	if err != nil {
		return nil, err
	}
	return search.End, nil
}

// searchOptions are the options in the query of a search.
type searchOptions struct {
	query  headerfile.Query // without the groups
	groups groups.Policy
	count  int
	after  searchPlace
}

// searchPlace is where a page ended, with the last article that was looked at:
// its history ID, and its number if the search covers one group. A search that
// reads the articles of a group knows only the number, and one that began so
// goes on so. The zero place is the beginning.
type searchPlace struct{ id, number int64 }

func (c *call) searchOptions() (searchOptions, error) {
	options := searchOptions{count: searchPage}
	everything, _ := groups.Compile("*")
	options.groups = everything
	values, err := url.ParseQuery(c.URL.RawQuery)
	if err != nil {
		return options, badRequest("The query is not valid.")
	}
	for name, given := range values {
		if len(given) > 1 {
			return options, badRequest(strconv.Quote(name) + " is there twice.")
		}
		value := given[0]
		var valid bool
		switch name {
		case "subject", "author":
			if len(value) > maxSearchText {
				return options, badRequest(fmt.Sprintf("%q must have at most %d bytes.", name, maxSearchText))
			}
			if words := searchWords(value); name == "subject" {
				options.query.Subject = words
			} else {
				options.query.Author = words
			}
		case "groups":
			if value == "" {
				continue
			}
			if options.groups, err = groups.Compile(value); err != nil || len(value) > maxRuleGroups {
				return options, badRequest(`"groups" must be a pattern such as *, or comp.lang.*,!comp.lang.c, of at most ` + strconv.Itoa(maxRuleGroups) + ` characters.`)
			}
		case "first", "last":
			if value == "" {
				continue
			}
			day, err := searchDay(value)
			if err != nil {
				return options, badRequest(fmt.Sprintf("%q must be a day such as 2026-12-16, or 2026-12-16+01:00 for one of that time zone. A plus sign in it is written %%2B.", name))
			}
			if name == "first" {
				options.query.From = day
			} else {
				options.query.To = day.Add(24 * time.Hour)
			}
		case "count":
			if options.count, err = strconv.Atoi(value); err != nil || options.count < 1 || options.count > maxSearchPage {
				return options, badRequest(fmt.Sprintf(`"count" must be a number from 1 to %d.`, maxSearchPage))
			}
		case "page":
			if options.after, valid = c.unseal(value); !valid {
				return options, badRequest(`"page" must be the "next" of an answer.`)
			}
		default:
			return options, badRequest("There is no option " + strconv.Quote(name) + ".")
		}
	}
	switch words := len(options.query.Subject) + len(options.query.Author); {
	case words == 0:
		return options, badRequest(`A search needs a word in "subject" or "author".`)
	case words > maxSearchWords:
		return options, badRequest(fmt.Sprintf("A search has at most %d words.", maxSearchWords))
	}
	if from, to := options.query.From, options.query.To; !from.IsZero() && !to.IsZero() && !from.Before(to) {
		return options, badRequest(`"first" is after "last".`)
	}
	if _, err := options.query.Matcher(); err != nil {
		return options, badRequest("A word of the search has only accents or characters that are not seen.")
	}
	return options, nil
}

// searchWords takes apart what a user typed: blanks separate words, and quotes
// begin and end a phrase, whose blanks belong to it. The last phrase needs no
// end. Phones turn straight quotes into others, so these count too.
func searchWords(typed string) []string {
	var words []string
	var word strings.Builder
	end := func() {
		if text := word.String(); strings.TrimSpace(text) != "" {
			words = append(words, text)
		}
		word.Reset()
	}
	quoted := false
	for _, r := range typed {
		switch {
		case strings.ContainsRune(`"“”„`, r):
			end()
			quoted = !quoted
		case !quoted && unicode.IsSpace(r):
			end()
		default:
			word.WriteRune(r)
		}
	}
	end()
	return words
}

// searchDay returns the beginning of a day, in UTC or in the zone that it names.
func searchDay(value string) (time.Time, error) {
	if day, err := time.Parse(time.DateOnly, value); err == nil {
		return day, nil
	}
	return time.Parse(time.DateOnly+"Z07:00", value)
}

// placeCipher encrypts the places of an account's searches. A history ID in
// clear would tell how many articles were filed between two hits, also in groups
// that the account may not see. The key needs no keeping: it lasts as long as the
// sessions of the account.
func (c *call) placeCipher() cipher.Block {
	key := sha256.Sum256([]byte("place in a search\n" + c.Identity.PasswordMark()))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err) // Only for a key of another length.
	}
	return block
}

// placeBytes is how many bytes of a sealed place each of its numbers has. The
// rest is zero, by which a text that is no place is noticed.
const placeBytes = 6

func (c *call) seal(place searchPlace) string {
	var text [aes.BlockSize]byte
	for i, number := range []int64{place.id, place.number} {
		var whole [8]byte
		binary.BigEndian.PutUint64(whole[:], uint64(number))
		copy(text[i*placeBytes:], whole[8-placeBytes:])
	}
	c.placeCipher().Encrypt(text[:], text[:])
	return base64.RawURLEncoding.EncodeToString(text[:])
}

func (c *call) unseal(sealed string) (place searchPlace, ok bool) {
	text, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil || len(text) != aes.BlockSize {
		return place, false
	}
	c.placeCipher().Decrypt(text, text)
	for i, number := range []*int64{&place.id, &place.number} {
		var whole [8]byte
		copy(whole[8-placeBytes:], text[i*placeBytes:][:placeBytes])
		*number = int64(binary.BigEndian.Uint64(whole[:]))
	}
	return place, [aes.BlockSize - 2*placeBytes]byte(text[2*placeBytes:]) == [aes.BlockSize - 2*placeBytes]byte{}
}

// foundPage is a page of a search. next is nil if there is nothing after it.
type foundPage struct {
	found     []*foundArticle
	next      *searchPlace
	onlyGroup string
}

func (s *service) searchPage(c *call, options searchOptions, covered map[string]bool) (foundPage, error) {
	if options.after.id != 0 || options.after.number == 0 {
		page, err := s.searchHeaders(c, options, covered)
		if !errors.Is(err, reader.ErrNoHeaderFile) {
			return page, err
		}
	}
	if len(covered) != 1 {
		return foundPage{}, errGroupNeeded
	}
	if options.after.id != 0 && options.after.number == 0 {
		return foundPage{}, badRequest(`"page" is from a search with other options.`)
	}
	for name := range covered {
		if group, visible := c.View.Group(name); visible {
			return s.searchGroup(c.Context(), group, options)
		}
	}
	return foundPage{}, nil
}

// searchHeaders makes a page with the header file. Hits whose articles have gone
// are left out and others looked for, up to a limit. So a page can have fewer
// hits than asked for, even none, and yet another one after it.
//
// It looks for one hit more than the page has. So a page that says there is
// another one is only followed by an empty one if articles go meanwhile, or at
// the limit.
func (s *service) searchHeaders(c *call, options searchOptions, covered map[string]bool) (foundPage, error) {
	query := options.query
	query.Group = func(name []byte) bool { return covered[string(name)] }
	last := options.after
	query.Before = last.id
	var page foundPage
	began, lookedUp := time.Now(), 0
	for query.Limit = options.count + 1; ; query.Limit = min(2*query.Limit, maxSearchBatch) {
		hits, err := c.View.Search(c.Context(), query)
		if err != nil {
			return foundPage{}, err
		}
		found, err := s.lookUp(c.Context(), c.View, hits)
		if err != nil {
			return foundPage{}, err
		}
		for i, article := range found {
			if article != nil && len(page.found) == options.count {
				page.next = &last
				return page, nil
			}
			if article != nil {
				page.found = append(page.found, article)
			}
			last = searchPlace{id: hits[i].ID}
			if len(covered) == 1 {
				at := slices.IndexFunc(hits[i].Groups, func(group headerfile.Group) bool { return covered[group.Name] })
				last.number = hits[i].Groups[max(at, 0)].Number
			}
		}
		if len(hits) < query.Limit {
			return page, nil
		}
		if lookedUp += len(hits); lookedUp >= maxHitsLookedUp || time.Since(began) > searchTime {
			page.next = &last
			return page, nil
		}
		query.Before = last.id
	}
}

// lookUp reads the articles of hits. One that has gone or cannot be read is nil.
func (s *service) lookUp(ctx context.Context, view *reader.View, hits []headerfile.Hit) ([]*foundArticle, error) {
	return s.readFound(ctx, len(hits), nil, func(ctx context.Context, i int) (reader.Article, error) {
		return view.Hit(ctx, hits[i])
	})
}

// readFound calls read for 0 to n-1, as inParallel does, and returns those of
// the articles that match. Without matches all do. One that has gone or that the
// disk does not give is nil. But if at least allUnreadable are of the second
// kind and none can be read, the storage is broken, and that is the error.
func (s *service) readFound(ctx context.Context, n int, matches func(reader.Article) bool, read func(ctx context.Context, i int) (reader.Article, error)) ([]*foundArticle, error) {
	found := make([]*foundArticle, n)
	var readable, unreadable atomic.Int64
	var failure atomic.Pointer[error]
	err := s.reading.inParallel(ctx, n, func(ctx context.Context, i int) error {
		article, err := read(ctx, i)
		switch {
		case errors.Is(err, reader.ErrNoArticle):
			return nil
		case errors.Is(err, reader.ErrUnreadable):
			unreadable.Add(1)
			failure.CompareAndSwap(nil, &err)
			return nil
		case err != nil:
			return err
		}
		readable.Add(1)
		if matches == nil || matches(article) {
			found[i] = newFoundArticle(article)
		}
		return nil
	})
	if err != nil || unreadable.Load() == 0 {
		return found, err
	}
	if readable.Load() == 0 && unreadable.Load() >= allUnreadable {
		return nil, *failure.Load()
	}
	// Each search finds the same ones again.
	now, last := time.Now().UnixNano(), s.unreadableLogged.Load()
	if now-last >= int64(time.Hour) && s.unreadableLogged.CompareAndSwap(last, now) {
		slog.Warn("a search or a thread leaves out an article that cannot be read; others are not logged for an hour", "error", *failure.Load())
	}
	return found, nil
}

// searchGroup makes a page without the header file, from the articles of one
// group. It goes back through its numbers, and stops at a limit as
// searchHeaders does.
func (s *service) searchGroup(ctx context.Context, group reader.Group, options searchOptions) (foundPage, error) {
	page := foundPage{onlyGroup: group.Name}
	matches, err := options.query.Matcher()
	if err != nil {
		return page, err
	}
	numbers, err := group.Watermarks(ctx)
	if err != nil {
		return page, err
	}
	high := numbers.High
	if options.after.number > 0 {
		high = min(high, options.after.number-1)
	}
	if numbers.First == 0 {
		return page, nil
	}
	// Many numbers in a row can have no article, so a part grows until it has
	// one.
	const part, largestPart = 512, 16_384
	began, read := time.Now(), 0
	for size := int64(part); high >= numbers.First; {
		entries, err := listRanges(ctx, group, []userdb.Range{{First: max(high-size+1, numbers.First), Last: high}})
		if err != nil {
			return page, err
		}
		found, err := s.readFound(ctx, len(entries), func(article reader.Article) bool { return matches(searchRow(article)) },
			func(ctx context.Context, i int) (reader.Article, error) { return group.Read(ctx, entries[i]) })
		if err != nil {
			return page, err
		}
		for i, article := range slices.Backward(found) {
			if article == nil {
				continue
			}
			if len(page.found) == options.count {
				page.next = &searchPlace{number: entries[i].Number + 1}
				return page, nil
			}
			page.found = append(page.found, article)
		}
		high -= size
		read += len(entries)
		if high >= numbers.First && (read >= maxArticlesSearched || time.Since(began) > searchTime) {
			page.next = &searchPlace{number: high + 1}
			return page, nil
		}
		if len(entries) == 0 {
			size = min(2*size, largestPart)
		} else {
			size = part
		}
	}
	return page, nil
}

// searchRow is the row that the header file would have of an article, as far as
// a Matcher looks at it.
func searchRow(found reader.Article) headerfile.Row {
	header, _, _ := strings.Cut(string(found.Raw), "\r\n\r\n")
	fields := articletext.Fields([]byte(header), "subject", "from", "date", "injection-date")
	row := headerfile.Row{
		Subject: articletext.DecodeField("Subject", fields["subject"]),
		Posted:  articletext.SentDate(string(fields["date"]), string(fields["injection-date"])),
	}
	row.Name, _ = articletext.SplitAuthor(articletext.DecodeField("From", fields["from"]))
	_, row.Address = articletext.SplitAuthor(string(fields["from"]))
	return row
}

// states tells what the user did to articles in any group. It has a borrowed
// database, which the caller gives back.
type states struct {
	db         *userdb.DB
	subscribed map[string]bool
	groups     map[string]groupStates
}

type groupStates struct {
	read   []userdb.Range
	marked map[int64]string
}

func (s *service) openStates(c *call) (*states, error) {
	db, err := s.users.BorrowExisting(c.Context(), c.Identity.AccountID())
	if err != nil {
		return nil, err
	}
	stored, err := db.Subscriptions(c.Context())
	if err != nil {
		db.Return()
		return nil, err
	}
	opened := &states{db: db, subscribed: make(map[string]bool), groups: make(map[string]groupStates)}
	for _, name := range stored.Groups {
		opened.subscribed[name] = true
	}
	return opened, nil
}

// place chooses the group to open an article in: one that is preferred, and
// among several one that the user subscribes to. It returns the article's
// state there, too.
func (s *states) place(ctx context.Context, memberships []articles.GroupMembership, preferred func(group string) bool) (articles.GroupMembership, string, error) {
	rank := func(group string) int {
		rank := 0
		if preferred(group) {
			rank = 2
		}
		if s.subscribed[group] {
			rank++
		}
		return rank
	}
	chosen := memberships[0]
	for _, other := range memberships[1:] {
		if rank(other.Group) > rank(chosen.Group) {
			chosen = other
		}
	}
	group, known := s.groups[chosen.Group]
	if !known {
		marks, err := s.db.Marks(ctx, chosen.Group)
		if err != nil {
			return chosen, "", err
		}
		group = groupStates{marks.Read, markedStates(marks)}
		s.groups[chosen.Group] = group
	}
	return chosen, stateOf(group.read, group.marked, chosen.Number), nil
}
