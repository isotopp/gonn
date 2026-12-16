package articlestest

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"time"

	"gonn/internal/spool"
)

const (
	// steps is the length of a run. With stepTime on average between two
	// steps, a run covers two months: twice the history window, and enough
	// weeks to forget some.
	steps    = 600
	stepTime = 160 * time.Minute

	day = 24 * time.Hour
	// historyWindow stands for articles.history-window.
	historyWindow = 30 * day
	// maxDateAhead is how far ahead of its arrival admission lets an
	// article be dated.
	maxDateAhead = day
	// extraMemory is how much longer than the history window a store that
	// forgets by the week may know an ID: the rest of the week in which the
	// article arrived, and a day because it can be dated ahead.
	extraMemory = 7*day + maxDateAhead
	// maxFilingTime is how long before its filing an article can have
	// arrived. It is less than the margin ArrivalsSince allows for that.
	maxFilingTime = 9 * time.Minute
)

// groupNames are the groups articles are filed in. Some are prefixes of
// others or differ only in case, because a store that builds its keys from
// the names can confuse those.
var groupNames = []string{"a", "a.b", "a.b.c", "A", "b", "junk"}

// The buffers, and the metabuf of each. The archive is cleared rarely, so it
// retains articles that are older than the history window.
var (
	archive  = [16]byte{2, 1}
	buffers  = [][16]byte{{1}, {2}, archive}
	metabufs = map[[16]byte]string{{1}: "ring", {2}: "ring", archive: "archive"}
)

var accounts = []string{"reader", "other"}

// errRefused is the error of a callback that refuses its filing.
var errRefused = errors.New("refused by the callback")

// Options select what a comparison leaves out or tolerates. The zero value
// runs every operation and tolerates no difference.
type Options struct {
	// RemembersLonger allows the one difference between the SQLite store
	// and a store that forgets history by the week: the second store may
	// know an expired ID for up to eight days longer. It may never forget
	// one that the first store knows.
	//
	// The days count from the arrival, because that decides the week. So a
	// store may know an ID for the history window and eight days after the
	// article arrived, however old the article was then.
	RemembersLonger bool
	// WithoutExpiry leaves out what removes articles or history and what
	// serves it: buffer references, metabufs and pruning. It is for a store
	// that can only file and read yet.
	WithoutExpiry bool
}

// Compare opens both stores and runs one random series of operations against
// them. It returns an error that describes the first answer in which got
// differs from want, with the seed and the step. The same seed repeats the
// same operations.
//
// An answer that both stores refuse in the same way is the same answer, but
// a query that fails for any other reason is an error, also if it fails in
// both.
func Compare(ctx context.Context, seed uint64, want, got Side, options Options) error {
	r := &run{
		// The SQLite driver starts a goroutine for each query that can be
		// cancelled, which takes longer than the query.
		ctx: context.WithoutCancel(ctx), seed: seed, options: options, rng: rand.New(rand.NewPCG(seed, 0)),
		want: &side{Side: want, overwritten: map[string]map[int64]string{}},
		got:  &side{Side: got, overwritten: map[string]map[int64]string{}},
		now:  time.Unix(1_790_000_000, 0).UTC(), articles: map[string]times{},
	}
	r.open()
	for r.step = 1; r.step <= steps && r.err == nil; r.step++ {
		r.operation()
	}
	if r.err == nil {
		r.reopen()
		for _, id := range r.ids {
			r.compareKnown(id)
		}
		for _, id := range r.owned {
			r.compareOwner(id)
		}
	}
	r.close()
	return r.err
}

// run is one comparison. The random operations must depend only on rng, so
// that a seed repeats them.
type run struct {
	ctx       context.Context
	seed      uint64
	options   Options
	rng       *rand.Rand
	want, got *side

	step int
	now  time.Time
	// cutoff is that of the last pruning: history is forgotten only then.
	cutoff time.Time
	// ids are all Message-IDs offered for filing so far, oldest first, with
	// their dates in articles.
	ids      []string
	articles map[string]times
	// owned are the IDs a filing recorded an owner for.
	owned []string
	// err describes the first difference. Later ones do not replace it, so
	// a step need not stop in the middle.
	err error
}

// times are the dates of a Message-ID. An ID names one article, so its
// posting date never changes. arrived is that of the last filing that was
// not refused.
type times struct {
	posted, arrived time.Time
}

// side is one of the stores with the history IDs it gave out.
type side struct {
	Side
	Store
	// overwritten names the articles whose references a metabuf cleared as
	// overwritten, by history ID. Its ring horizon is one of them. A store
	// may use the ID of a forgotten article again, so the last one counts.
	overwritten map[string]map[int64]string
	// cleared are references cleared earlier. Clearing them again must do
	// nothing.
	cleared []BufferReference
}

func (r *run) fail(format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf("seed %d, step %d: %s", r.seed, r.step, fmt.Sprintf(format, args...))
	}
}

// differ records that the stores gave different answers. Of two lists it
// shows the first entry that differs.
func (r *run) differ(question string, want, got any) {
	if a, ok := want.(answer); ok {
		b := got.(answer)
		x, y := reflect.ValueOf(a.value), reflect.ValueOf(b.value)
		if a.err == nil && b.err == nil && x.Kind() == reflect.Slice && y.Kind() == reflect.Slice {
			i, n := 0, min(x.Len(), y.Len())
			for i < n && reflect.DeepEqual(x.Index(i).Interface(), y.Index(i).Interface()) {
				i++
			}
			question = fmt.Sprintf("%s: entry %d of %d and %d", question, i+1, x.Len(), y.Len())
			entry := func(list reflect.Value) any {
				if i == list.Len() {
					return "none"
				}
				return list.Index(i).Interface()
			}
			want, got = entry(x), entry(y)
		}
	}
	r.fail("%s\n%s: %+v\n%s: %+v", question, r.want.Name, want, r.got.Name, got)
}

// answer is what a store replied. Its error is compared by kind, because the
// stores word their errors differently.
type answer struct {
	value any
	err   error
}

func (a answer) same(b answer) bool {
	if kindOf(a.err) != kindOf(b.err) {
		return false
	}
	// An empty list is the same as none.
	if x, y := reflect.ValueOf(a.value), reflect.ValueOf(b.value); x.Kind() == reflect.Slice && y.Kind() == reflect.Slice && x.Len() == 0 && y.Len() == 0 {
		return true
	}
	return reflect.DeepEqual(a.value, b.value)
}

// errorKind is an error as far as the callers of a store tell it apart.
type errorKind string

const (
	noError     errorKind = "none"
	known       errorKind = "known"
	unavailable errorKind = "unavailable"
	refused     errorKind = "refused"
	cancelled   errorKind = "cancelled"
	otherError  errorKind = "other"
)

func kindOf(err error) errorKind {
	switch {
	case err == nil:
		return noError
	case errors.Is(err, errKnown):
		return known
	case errors.Is(err, spool.ErrUnavailable):
		return unavailable
	case errors.Is(err, errRefused):
		return refused
	case errors.Is(err, context.Canceled):
		return cancelled
	default:
		return otherError
	}
}

// ask puts a question to both stores, compares the answers, and returns
// them.
func ask[T any](r *run, question string, query func(*side) (T, error)) (want, got T) {
	want, wantErr := query(r.want)
	got, gotErr := query(r.got)
	a, b := answer{want, wantErr}, answer{got, gotErr}
	if !a.same(b) || kindOf(wantErr) == otherError {
		r.differ(question, a, b)
	}
	return want, got
}

// change applies a change that returns nothing to both stores.
func (r *run) change(what string, apply func(*side) error) {
	ask(r, what, func(s *side) (struct{}, error) { return struct{}{}, apply(s) })
}

// optional is the answer to a question that can have none.
type optional[T any] struct {
	value T
	found bool
}

func (r *run) open() {
	for _, s := range []*side{r.want, r.got} {
		store, err := s.Open(r.ctx)
		if err != nil {
			r.fail("open %s: %v", s.Name, err)
			return
		}
		s.Store = store
	}
}

func (r *run) close() {
	for _, s := range []*side{r.want, r.got} {
		if s.Store == nil {
			continue
		}
		if err := s.Close(); err != nil {
			r.fail("close %s: %v", s.Name, err)
		}
		s.Store = nil
	}
}

// reopen closes and opens the stores, and compares all they hold except the
// single articles, of which there are many.
func (r *run) reopen() {
	r.close()
	if r.open(); r.err != nil {
		return
	}
	for _, group := range append(slices.Clone(groupNames), "unknown.group") {
		r.compareGroup(group)
	}
	r.compareArrivals()
	if r.options.WithoutExpiry {
		return
	}
	for _, buffer := range buffers {
		r.compareBuffer(buffer)
	}
	for _, metabuf := range []string{"ring", "archive", "unknown"} {
		r.compareMetabuf(metabuf)
	}
}

// operation runs one random operation.
func (r *run) operation() {
	r.now = r.now.Add(time.Duration(r.rng.Int64N(int64(2 * stepTime))))
	if r.rng.IntN(1000) == 0 { // gonn was down, or the feed was.
		r.now = r.now.Add(time.Duration(r.rng.Int64N(int64(10 * day))))
	}
	switch n := r.rng.IntN(1000); {
	case n < 760:
		r.file()
	case n < 800:
		r.compareOffer(r.pick())
		r.compareArticle(r.pick())
		r.compareOwner(r.pickOwned())
	case n < 840:
		r.compareGroup(groupNames[r.rng.IntN(len(groupNames))])
	case n < 845:
		r.compareArrivals()
	case n < 848:
		r.reopen()
	case r.options.WithoutExpiry:
		r.file()
	case n < 940:
		r.clear()
	case n < 950:
		r.clearAgain()
	case n < 954:
		r.markUnavailable()
	case n < 975:
		r.turnMetabuf()
	default:
		r.prune()
	}
}

// pick returns a Message-ID to ask about: often a recent one, at times an old
// one or one that was never filed.
func (r *run) pick() string {
	n := len(r.ids)
	switch {
	case n == 0 || r.rng.IntN(20) == 0:
		return "<unknown@example.net>"
	case r.rng.IntN(2) == 0:
		return r.ids[n-1-r.rng.IntN(min(n, 50))]
	default:
		return r.ids[r.rng.IntN(n)]
	}
}

// pickOwned returns a Message-ID that probably has an owner.
func (r *run) pickOwned() string {
	if len(r.owned) == 0 || r.rng.IntN(10) == 0 {
		return r.pick()
	}
	return r.owned[r.rng.IntN(len(r.owned))]
}

// filing is a call of Record: what it files, and what its callback does.
type filing struct {
	article Article
	actions []action
	// cancelled gives up on the filing before it starts.
	cancelled bool
}

// action is one thing a callback does. It must not depend on which store the
// callback runs on.
type action func(Filing) answer

// file files an article or only its history, at times one that is known, one
// that is invalid, or one whose callback fails.
func (r *run) file() {
	var f filing
	arrived := r.now.Add(-time.Duration(r.rng.Int64N(int64(maxFilingTime))))
	id := r.chooseID(arrived)
	f.article.History = History{MessageID: id, PostedAt: r.articles[id].posted, ArrivedAt: arrived}
	if r.rng.IntN(10) != 0 {
		f.article.Body = r.body()
	}

	var targets []string
	for r.rng.IntN(4) == 0 {
		target := r.pick() // This can be the article itself.
		targets = append(targets, target)
		f.actions = append(f.actions, withdraw(target))
	}
	owned := r.rng.IntN(10) == 0
	if owned {
		f.actions = append(f.actions, r.own(f.article.History))
		r.owned = append(r.owned, id)
	}
	if r.rng.IntN(10) == 0 {
		target, account, now := r.pickOwned(), accounts[r.rng.IntN(len(accounts))], r.now
		f.actions = append(f.actions, func(filing Filing) answer {
			key, found, err := filing.OwnedPostKey(target, account, now)
			return answer{optional[[32]byte]{key, found}, err}
		})
	}
	// Every way to fail leaves nothing of the filing behind.
	switch r.rng.IntN(40) {
	case 0, 1, 2:
		f.actions = append(f.actions, func(Filing) answer { return answer{err: errRefused} })
	case 3:
		f.cancelled = true
	case 4:
		r.spoil(&f.article)
	}

	if failed := r.record(f); failed {
		r.compareArticle(id)
		if f.article.Body != nil {
			for _, group := range f.article.Body.FiledGroups {
				r.compareWatermarks(group)
			}
		}
	}
	for _, id := range append(targets, id) {
		r.compareIndexed(id)
	}
	if owned {
		r.compareOwner(id)
	}
}

// chooseID returns a new Message-ID with a posting date, or one that was
// offered before.
func (r *run) chooseID(arrived time.Time) string {
	oldest := arrived.Add(-historyWindow)
	if len(r.ids) > 0 && r.rng.IntN(8) == 0 {
		// Admission refuses an article older than the history window, so
		// that its ID can be forgotten. An article that arrived just before
		// the last pruning and is filed after it falls between the two.
		id := r.pick()
		if dates, ok := r.articles[id]; ok && !dates.posted.Before(oldest) && !dates.posted.Before(r.cutoff) {
			return id
		}
	}
	id := fmt.Sprintf("<%d.%d@example.net>", r.step, r.rng.Uint64())
	var posted time.Time
	switch n := r.rng.IntN(20); {
	case n == 0:
		posted = arrived.Add(maxDateAhead)
	case n == 1:
		posted = oldest.Add(time.Second)
	case n < 12:
		posted = arrived.Add(-time.Duration(r.rng.Int64N(int64(time.Hour))))
	default:
		posted = oldest.Add(time.Second + time.Duration(r.rng.Int64N(int64(historyWindow+maxDateAhead-time.Second))))
	}
	r.ids = append(r.ids, id)
	r.articles[id] = times{posted: posted.Truncate(time.Second)} // A Date header has no fractions.
	return id
}

// body returns the metadata of a body in a random buffer and one to three
// groups, at least one of which the site carries. It has no headers, because
// nothing reads those that the SQLite store keeps.
func (r *run) body() *BodyMetadata {
	// Bodies are written side by side, so they are not filed strictly in
	// the order of their positions.
	position := int64(r.step+r.rng.IntN(4))*steps + int64(r.step)
	body := &BodyMetadata{Token: spool.Token{
		BufferID: buffers[r.rng.IntN(len(buffers))], Position: position, Length: 1 + r.rng.Int64N(steps),
	}}
	for i, n := range r.rng.Perm(len(groupNames))[:1+r.rng.IntN(3)] {
		body.Newsgroups = append(body.Newsgroups, groupNames[n])
		if i == 0 || r.rng.IntN(2) == 0 {
			body.FiledGroups = append(body.FiledGroups, groupNames[n])
		}
	}
	r.rng.Shuffle(len(body.Newsgroups), reflect.Swapper(body.Newsgroups))
	return body
}

// spoil makes an article invalid.
func (r *run) spoil(article *Article) {
	n := r.rng.IntN(4)
	if article.Body == nil || n == 0 {
		article.ArrivedAt = time.Time{}
		return
	}
	switch body := article.Body; n {
	case 1:
		body.FiledGroups = nil
	case 2:
		body.FiledGroups = append(body.FiledGroups, "not.in.newsgroups")
	case 3:
		body.Newsgroups = append(body.Newsgroups, body.Newsgroups[0])
	}
}

// withdraw makes an article unavailable if it has a body, as admission does.
func withdraw(target string) action {
	return func(filing Filing) answer {
		token, err := filing.Token(target)
		if errors.Is(err, spool.ErrUnavailable) {
			return answer{value: "nothing to withdraw"}
		}
		if err == nil {
			err = filing.Withdraw(target)
		}
		return answer{token, err}
	}
}

// own records an owner, at times with a deadline that has passed, which
// fails the filing.
func (r *run) own(history History) action {
	lifetime := time.Duration(r.rng.Int64N(int64(2 * historyWindow)))
	if r.rng.IntN(10) == 0 {
		lifetime = 0
	}
	owner := PostOwnership{
		AccountID: accounts[r.rng.IntN(len(accounts))], Key: [32]byte{byte(r.step), byte(r.step >> 8), 1},
		ExpiresAt: history.ArrivedAt.Add(lifetime),
	}
	return func(filing Filing) answer { return answer{err: filing.RecordOwner(history, owner)} }
}

// record runs a filing on both stores. Unlike a question, it may fail with
// any error, but must then fail in both. It reports whether it did.
func (r *run) record(f filing) (failed bool) {
	on := func(s *side) ([]answer, error) {
		ctx, cancel := context.WithCancel(r.ctx)
		defer cancel()
		if f.cancelled {
			cancel()
		}
		var answers []answer
		err := s.Record(ctx, f.article, func(filing Filing) error {
			answers = nil // The store may have to start again.
			for _, act := range f.actions {
				a := act(filing)
				answers = append(answers, a)
				if a.err != nil {
					return a.err
				}
			}
			return nil
		})
		return answers, err
	}
	wantAnswers, wantErr := on(r.want)
	gotAnswers, gotErr := on(r.got)
	question := fmt.Sprintf("Record %s, body %+v, posted %v, arrived %v", f.article.MessageID, f.article.Body, f.article.PostedAt, f.article.ArrivedAt)
	if a, b := (answer{err: wantErr}), (answer{err: gotErr}); !a.same(b) {
		r.differ(question, a, b)
	}
	if !slices.EqualFunc(wantAnswers, gotAnswers, answer.same) {
		r.differ(question+": inside the callback", wantAnswers, gotAnswers)
	}
	if wantErr == nil {
		dates := r.articles[f.article.MessageID]
		dates.arrived = f.article.ArrivedAt
		r.articles[f.article.MessageID] = dates
	}
	return wantErr != nil
}

// compareOffer asks what decides about an offer: whether the ID is in history
// or still has an owner.
func (r *run) compareOffer(id string) {
	r.compareMemory("KnownForOffer "+id, id, func(s *side) (bool, error) { return s.KnownForOffer(r.ctx, id, r.now) })
}

func (r *run) compareKnown(id string) {
	r.compareMemory("Known "+id, id, func(s *side) (bool, error) { return s.Known(r.ctx, id) })
}

// compareArticle asks for the article of a Message-ID.
func (r *run) compareArticle(id string) {
	r.compareKnown(id)
	ask(r, "Token "+id, func(s *side) (spool.Token, error) { return s.Token(r.ctx, id) })
	r.compareIndexed(id)
}

func (r *run) compareIndexed(id string) {
	ask(r, "IndexedArticle "+id, func(s *side) (IndexedArticle, error) { return s.IndexedArticle(r.ctx, id) })
}

// compareMemory asks whether an ID is known. This is the only place where
// the stores may differ, and only as Options.RemembersLonger says.
func (r *run) compareMemory(question, id string, query func(*side) (bool, error)) {
	want, wantErr := query(r.want)
	got, gotErr := query(r.got)
	if wantErr != nil || gotErr != nil {
		r.differ(question, wantErr, gotErr)
		return
	}
	if want == got {
		return
	}
	arrived := r.articles[id].arrived
	if r.options.RemembersLonger && got && arrived.After(r.cutoff.Add(-extraMemory)) {
		return
	}
	if arrived.IsZero() {
		question += ", which was never filed"
	} else {
		question += fmt.Sprintf(", which arrived %v, with history pruned before %v", arrived, r.cutoff)
	}
	r.differ(question, want, got)
}

func (r *run) compareOwner(id string) {
	for _, account := range accounts {
		ask(r, fmt.Sprintf("OwnedPostKey %s of %s", id, account), func(s *side) (optional[[32]byte], error) {
			key, found, err := s.OwnedPostKey(r.ctx, id, account, r.now)
			return optional[[32]byte]{key, found}, err
		})
	}
}

func (r *run) compareWatermarks(group string) {
	ask(r, "GroupWatermarks "+group, func(s *side) (GroupWatermarks, error) { return s.GroupWatermarks(r.ctx, group) })
}

// compareGroup reads a group as a whole and at random numbers, also at zero,
// below it and past the end.
func (r *run) compareGroup(group string) {
	summary, _ := ask(r, "GroupSummary "+group, func(s *side) (GroupSummary, error) { return s.GroupSummary(r.ctx, group) })
	r.compareWatermarks(group)
	list := func(first, last int64, limit int) {
		ask(r, fmt.Sprintf("GroupArticles %s, %d to %d, limit %d", group, first, last, limit), func(s *side) ([]GroupArticle, error) {
			return s.GroupArticles(r.ctx, group, first, last, limit)
		})
	}
	list(0, math.MaxInt64, math.MaxInt32)
	list(-5, r.rng.Int64N(10)-5, 10)
	number := func() int64 { return r.rng.Int64N(summary.High+5) - 2 }
	for range 2 {
		first := number()
		list(first, first+r.rng.Int64N(50)-2, r.rng.IntN(30))
	}
	for _, before := range []int64{-r.rng.Int64N(2), number(), number(), math.MaxInt64} {
		ask(r, fmt.Sprintf("PreviousGroupArticle %s before %d", group, before), func(s *side) (optional[GroupArticle], error) {
			article, found, err := s.PreviousGroupArticle(r.ctx, group, before)
			return optional[GroupArticle]{article, found}, err
		})
	}
}

// compareArrivals walks through the articles that arrived since a random
// time. Only the whole walk is compared: a page is a number of history
// entries, and a store that forgets later has more of them.
func (r *run) compareArrivals() {
	since := r.now.Add(-time.Duration(r.rng.Int64N(int64(3 * day))))
	if r.rng.IntN(4) == 0 {
		since = r.now.Add(-2 * historyWindow)
	}
	limit := 1 + r.rng.IntN(200)
	ask(r, fmt.Sprintf("ArrivalsSince %v, %d at a time", since, limit), func(s *side) ([]Arrival, error) {
		var all []Arrival
		for before := int64(0); ; {
			page, next, err := s.ArrivalsSince(r.ctx, since, before, limit)
			all = append(all, page...)
			if err != nil || next == 0 {
				return all, err
			}
			if before != 0 && next >= before {
				return all, fmt.Errorf("the page before %d is followed by the one before %d", before, next)
			}
			before = next
		}
	})
}

// withoutID returns references without their history IDs, which can differ
// between the stores.
func withoutID(references []BufferReference) []BufferReference {
	references = slices.Clone(references)
	for i := range references {
		references[i].HistoryID = 0
	}
	return references
}

// references returns a page of a buffer's references for each store, with
// the stores' own history IDs.
func (r *run) references(buffer [16]byte, limit int, after, last func(*side) int64) (want, got []BufferReference) {
	pages := map[*side][]BufferReference{}
	ask(r, fmt.Sprintf("BufferReferencesAfter %v, limit %d", buffer[:2], limit), func(s *side) ([]BufferReference, error) {
		page, err := s.BufferReferencesAfter(r.ctx, buffer, after(s), last(s), limit)
		for i := range page {
			if i > 0 && page[i].HistoryID <= page[i-1].HistoryID {
				return nil, fmt.Errorf("history ID %d follows %d", page[i].HistoryID, page[i-1].HistoryID)
			}
		}
		pages[s] = page
		return withoutID(page), err
	})
	return pages[r.want], pages[r.got]
}

// compareBuffer reads the references to a buffer in every way there is.
func (r *run) compareBuffer(buffer [16]byte) {
	name := fmt.Sprint(buffer[:2])
	all := map[*side][]BufferReference{}
	ask(r, "VisitBufferReferences "+name, func(s *side) ([]BufferReference, error) {
		err := s.VisitBufferReferences(r.ctx, buffer, func(reference BufferReference) error {
			all[s] = append(all[s], reference)
			return nil
		})
		return withoutID(all[s]), err
	})
	ask(r, "NewestBufferArticle "+name, func(s *side) (optional[BufferArticle], error) {
		article, found, err := s.NewestBufferArticle(r.ctx, buffer)
		article.HistoryID = 0
		return optional[BufferArticle]{article, found}, err
	})
	limit := 1 + r.rng.IntN(200)
	ask(r, "BufferArticlesAfter "+name, func(s *side) (articles []BufferArticle, err error) {
		for after := int64(0); ; {
			page, err := s.BufferArticlesAfter(r.ctx, buffer, after, limit)
			if err != nil || len(page) == 0 {
				return articles, err
			}
			if last := page[len(page)-1].HistoryID; last > after {
				after = last
			} else {
				return nil, fmt.Errorf("the page after %d ends at %d", after, last)
			}
			for _, article := range page {
				article.HistoryID = 0
				articles = append(articles, article)
			}
		}
	})
	// The other answers must fit the references that were visited.
	for _, s := range []*side{r.want, r.got} {
		count, err := s.CountBufferReferences(r.ctx, buffer)
		if err != nil || count != int64(len(all[s])) {
			r.fail("%s: CountBufferReferences %s: %d, %v; visited %d", s.Name, name, count, err, len(all[s]))
		}
		newest := int64(0)
		if len(all[s]) > 0 {
			newest = all[s][len(all[s])-1].HistoryID
		}
		if last, err := s.LastBufferReference(r.ctx, buffer); err != nil || last != newest {
			r.fail("%s: LastBufferReference %s: %d, %v; visited up to %d", s.Name, name, last, err, newest)
		}
		page, err := s.BufferReferencesAfter(r.ctx, buffer, 0, newest, max(len(all[s]), 1))
		if err != nil || !(answer{value: page}).same(answer{value: all[s]}) {
			r.fail("%s: BufferReferencesAfter %s: %+v, %v; visited %+v", s.Name, name, page, err, all[s])
		}
	}
}

// compareMetabuf compares a metabuf's turn and its ring horizon, as the
// article it stands for.
func (r *run) compareMetabuf(metabuf string) {
	ask(r, "MetabufTurn "+metabuf, func(s *side) (optional[MetabufTurn], error) {
		turn, found, err := s.MetabufTurn(r.ctx, metabuf)
		return optional[MetabufTurn]{turn, found}, err
	})
	horizons := map[*side]int64{}
	id, _ := ask(r, "MetabufHorizon "+metabuf, func(s *side) (string, error) {
		horizon, err := s.MetabufHorizon(r.ctx, metabuf)
		if err != nil || horizon == 0 {
			return "", err
		}
		horizons[s] = horizon
		id, ok := s.overwritten[metabuf][horizon]
		if !ok {
			return "", fmt.Errorf("horizon %d is no article that was overwritten", horizon)
		}
		return id, nil
	})
	if id == "" || r.err != nil {
		return
	}
	// The old store loses the arrival with the history. A new one need not.
	if remembered, err := r.want.Known(r.ctx, id); err != nil || !remembered {
		return
	}
	ask(r, "HistoryArrival of the horizon "+id, func(s *side) (optional[time.Time], error) {
		arrived, found, err := s.HistoryArrival(r.ctx, horizons[s])
		return optional[time.Time]{arrived, found}, err
	})
}

// clear clears references the way the wrap sweep and expiry do.
func (r *run) clear() {
	buffer := buffers[r.rng.IntN(len(buffers))]
	if buffer == archive && r.rng.IntN(8) != 0 {
		return
	}
	metabuf := metabufs[buffer]
	begin := func(*side) int64 { return 0 }
	end := func(*side) int64 { return math.MaxInt64 }
	limit := 1 + r.rng.IntN(40)
	switch r.rng.IntN(4) {
	case 0: // Expiry leaves gaps: it clears bodies in the middle.
		skipped, skippedGot := r.references(buffer, limit, begin, end)
		if r.err != nil || len(skipped) == 0 {
			return
		}
		lastOf := map[*side]int64{r.want: skipped[len(skipped)-1].HistoryID, r.got: skippedGot[len(skippedGot)-1].HistoryID}
		want, got := r.references(buffer, limit, func(s *side) int64 { return lastOf[s] }, end)
		r.clearReferences("", want, got)
	case 1: // A retired member is drained up to the ring horizon.
		horizons := map[*side]int64{}
		for _, s := range []*side{r.want, r.got} {
			horizon, err := s.MetabufHorizon(r.ctx, metabuf)
			if err != nil {
				r.fail("%s: MetabufHorizon %s: %v", s.Name, metabuf, err)
				return
			}
			horizons[s] = horizon
		}
		want, got := r.references(buffer, limit, begin, func(s *side) int64 { return horizons[s] - 1 })
		r.clearReferences("", want, got)
	default: // The ring overwrites the oldest. The withdrawn do not count.
		want, got := r.references(buffer, limit, begin, end)
		withdrawn := func(reference BufferReference) bool { return reference.Unavailable }
		remaining := func(reference BufferReference) bool { return !reference.Unavailable }
		r.clearReferences("", only(want, withdrawn), only(got, withdrawn))
		r.clearReferences(metabuf, only(want, remaining), only(got, remaining))
	}
}

func only(references []BufferReference, keep func(BufferReference) bool) []BufferReference {
	return slices.DeleteFunc(slices.Clone(references), func(reference BufferReference) bool { return !keep(reference) })
}

// clearReferences clears the same references in both stores: as overwritten
// by metabuf, or without a trace if metabuf is empty.
func (r *run) clearReferences(metabuf string, want, got []BufferReference) {
	if r.err != nil {
		return
	}
	entries := map[*side][]BufferReference{r.want: want, r.got: got}
	ask(r, fmt.Sprintf("clear %d references for %q", len(want), metabuf), func(s *side) (int64, error) {
		s.cleared = append(s.cleared, entries[s]...)
		if metabuf == "" {
			return s.ClearBodyReferences(r.ctx, entries[s])
		}
		if s.overwritten[metabuf] == nil {
			s.overwritten[metabuf] = map[int64]string{}
		}
		for _, entry := range entries[s] {
			s.overwritten[metabuf][entry.HistoryID] = entry.MessageID
		}
		return s.ClearOverwrittenReferences(r.ctx, metabuf, entries[s])
	})
	if len(want) > 0 {
		r.compareArticle(want[r.rng.IntN(len(want))].MessageID)
	}
	if metabuf != "" {
		r.compareMetabuf(metabuf)
	}
}

// clearAgain clears references that are gone, as two sweeps of the same
// buffer can.
func (r *run) clearAgain() {
	if len(r.want.cleared) == 0 {
		return
	}
	first := r.rng.IntN(len(r.want.cleared))
	last := min(first+20, len(r.want.cleared))
	ask(r, "clear references again", func(s *side) (int64, error) {
		return s.ClearBodyReferences(r.ctx, s.cleared[first:last])
	})
}

func (r *run) markUnavailable() {
	buffer := buffers[r.rng.IntN(len(buffers))]
	r.change(fmt.Sprintf("MarkBufferUnavailable %v", buffer[:2]), func(s *side) error {
		return s.MarkBufferUnavailable(r.ctx, buffer)
	})
	r.compareBuffer(buffer)
	for _, group := range groupNames {
		r.compareWatermarks(group)
	}
}

// turnMetabuf gives a metabuf a new turn, or forgets the metabuf.
func (r *run) turnMetabuf() {
	metabuf := metabufs[buffers[r.rng.IntN(len(buffers))]]
	if r.rng.IntN(10) == 0 {
		r.change("DeleteMetabufState "+metabuf, func(s *side) error { return s.DeleteMetabufState(r.ctx, metabuf) })
	} else {
		turn := MetabufTurn{Member: fmt.Sprintf("member-%d", r.rng.IntN(3)), End: r.rng.Int64N(1 << 40)}
		r.change("SetMetabufTurn "+metabuf, func(s *side) error { return s.SetMetabufTurn(r.ctx, metabuf, turn) })
	}
	r.compareMetabuf(metabuf)
}

// prune forgets history and ownership, as the daily expiry does.
func (r *run) prune() {
	r.cutoff = r.now.Add(-historyWindow)
	r.change("PruneHistory", func(s *side) error { return s.PruneHistory(r.ctx, r.cutoff) })
	ask(r, "PruneOwnedPosts", func(s *side) (int64, error) { return s.PruneOwnedPosts(r.ctx, r.now) })
	// Mistakes show at the edges: an ID is forgotten too soon just after the
	// cutoff, and remembered too long when extraMemory has passed.
	for _, id := range r.ids {
		dates := r.articles[id]
		if within(dates.posted, r.cutoff, 2*day) || within(dates.arrived, r.cutoff.Add(-extraMemory-2*day), 2*day) {
			r.compareOffer(id)
		}
	}
	r.compareOwner(r.pickOwned())
}

// within reports whether t is no earlier than start and less than length
// after it.
func within(t, start time.Time, length time.Duration) bool {
	return !t.Before(start) && t.Before(start.Add(length))
}
