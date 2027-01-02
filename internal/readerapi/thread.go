package readerapi

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/threads"
	"github.com/isotopp/gonn/internal/userdb"
)

// The limits of the thread of an article.
const (
	// maxThread is the most articles an answer has.
	maxThread = 1000
	// maxThreadRead is how many articles are read for it.
	maxThreadRead = maxMenu
	// maxThreadHits is how many hits the header file may give. It counts also
	// those that the account may not see. So it is far beyond any real thread,
	// and the answer does not tell when it is reached.
	maxThreadHits = 20_000
	// maxAbove is how many Message-IDs are looked up to find the articles above.
	maxAbove = 200
)

// articleThread is the answer to GET /groups/{group}/articles/{number}/thread.
type articleThread struct {
	Thread threadTree `json:"thread"`
	// More says that the thread has more articles than an answer, or may have
	// because gonn stopped looking.
	More bool `json:"more"`
	// OnlyGroup is the group in which answers were looked for because there is
	// no complete header file.
	OnlyGroup string `json:"onlyGroup,omitempty"`
}

// threadTree has the fields of a menuThread, except for those about rules and
// about what a menu leaves out.
type threadTree struct {
	Root         string          `json:"root"`
	Subject      string          `json:"subject"`
	StartMissing bool            `json:"startMissing,omitempty"`
	Articles     []threadArticle `json:"articles"`
}

// threadArticle is a menuArticle with its group, as a thread can go over
// several. No rule changes its state.
type threadArticle struct {
	Group     string    `json:"group"`
	Number    int64     `json:"number"`
	MessageID string    `json:"messageId"`
	From      string    `json:"from"`
	Date      time.Time `json:"date"`
	Lines     int       `json:"lines"`
	Depth     int       `json:"depth"`
	State     string    `json:"state"`
}

// getThread gives the whole thread of an article, in all groups that the
// account may see. The articles above are those that References names. The
// header file finds the answers below all of these, or without that file the
// articles nearby in the group do.
func (s *service) getThread(c *call, _ none) (articleThread, error) {
	article, err := c.article() // This gives back the database.
	if err != nil {
		return articleThread{}, err
	}
	end, err := s.beginSearch(c)
	if err != nil {
		return articleThread{}, err
	}
	defer end()

	asked := c.PathValue("group")
	var answer articleThread
	t, err := s.readAbove(c.Context(), c.View, newFoundArticle(article))
	if err != nil {
		return answer, err
	}
	err = s.readAnswers(c.Context(), c.View, t)
	if errors.Is(err, reader.ErrNoHeaderFile) {
		answer.OnlyGroup = asked
		err = s.readNearby(c.Context(), c.View, t, asked, article)
	}
	if err != nil {
		return answer, err
	}
	members := t.members()
	answer.More = t.cut || len(members) > maxThread
	members = members[:min(len(members), maxThread)]

	shelf, err := s.openStates(c)
	if err != nil {
		return answer, err
	}
	defer shelf.db.Return()
	var depths []threads.Entry
	answer.Thread, depths = buildThread(members)
	for i, entry := range depths {
		member := members[entry.Number]
		place, state, err := shelf.place(c.Context(), member.groups, func(group string) bool { return group == asked })
		if err != nil {
			return answer, err
		}
		answer.Thread.Articles[i] = threadArticle{
			Group: place.Group, Number: place.Number, MessageID: member.MessageID,
			From: member.From, Date: member.Date, Lines: member.Lines, Depth: entry.Depth, State: state,
		}
	}
	return answer, nil
}

// buildThread puts articles, the first of which was asked for, in the order of
// a thread. The Number of an entry is the place of its article in members. The
// articles of the tree are for the caller to fill in.
func buildThread(members []*foundArticle) (threadTree, []threads.Entry) {
	given := make([]threads.Article, len(members))
	for i, member := range members {
		given[i] = threads.Article{
			Number: int64(i), MessageID: member.MessageID, References: strings.Join(member.References, " "),
			Subject: member.Subject, Date: member.Date,
		}
	}
	// They belong together, but contradictory references can make several
	// trees. The one with the article asked for comes first then.
	built := threads.Build(given)
	own := slices.IndexFunc(built, func(thread threads.Thread) bool {
		return slices.ContainsFunc(thread.Articles, func(entry threads.Entry) bool { return entry.Number == 0 })
	})
	entries := slices.Clone(built[own].Articles)
	for i, thread := range built {
		if i != own {
			entries = append(entries, thread.Articles...)
		}
	}
	first, root := members[entries[0].Number], built[own].Root
	return threadTree{
		Root: cmp.Or(root, first.MessageID), Subject: first.Subject,
		StartMissing: root != "" && root != first.MessageID, Articles: make([]threadArticle, len(entries)),
	}, entries
}

// wholeThread collects the articles that may belong to a thread.
//
// What belongs to it is decided by members alone, from real Message-IDs and
// from articles that the account may see. The header file has only hashes, which
// somebody can make collide, and follows answers also through hidden articles.
// Such an answer must be left out: its place in the thread would tell that the
// hidden article is here.
type wholeThread struct {
	// above are the Message-IDs of the article itself and of all above it,
	// whether they are here or not.
	above []string
	// read are the articles that were read, by Message-ID, and order these
	// in the order of reading.
	read  map[string]*foundArticle
	order []string
	// cut says that a limit kept some from being read, or from being looked for.
	cut bool
}

func (t *wholeThread) add(found *foundArticle) {
	if found != nil && t.read[found.MessageID] == nil {
		t.read[found.MessageID] = found
		t.order = append(t.order, found.MessageID)
	}
}

// members returns the articles of the thread: those of above that are here, and
// all answers to these and to those that are not, and to the answers. The
// article itself is the first, and each comes after the one it answers.
func (t *wholeThread) members() []*foundArticle {
	answers := make(map[string][]string)
	for _, id := range t.order {
		if references := t.read[id].References; len(references) > 0 {
			parent := references[len(references)-1]
			answers[parent] = append(answers[parent], id)
		}
	}
	next, known := slices.Clone(t.above), make(map[string]bool)
	for _, id := range next {
		known[id] = true
	}
	var members []*foundArticle
	for ; len(next) > 0; next = next[1:] {
		if found := t.read[next[0]]; found != nil {
			members = append(members, found)
		}
		for _, id := range answers[next[0]] {
			if !known[id] {
				known[id] = true
				next = append(next, id)
			}
		}
	}
	return members
}

// readAbove reads the articles above one, by its References and by theirs:
// some newsreaders name only the nearest.
func (s *service) readAbove(ctx context.Context, view *reader.View, article *foundArticle) (*wholeThread, error) {
	t := &wholeThread{above: []string{article.MessageID}, read: make(map[string]*foundArticle)}
	t.add(article)
	known := map[string]bool{article.MessageID: true}
	for found := []*foundArticle{article}; len(found) > 0; {
		var next []string
		for _, below := range found {
			if below == nil {
				continue
			}
			for _, id := range slices.Backward(below.References) {
				if !known[id] && len(t.above)+len(next) < maxAbove {
					known[id] = true
					next = append(next, id)
				}
			}
		}
		t.above = append(t.above, next...)
		var err error
		found, err = s.readFound(ctx, len(next), nil, func(ctx context.Context, i int) (reader.Article, error) {
			return view.Article(ctx, next[i])
		})
		if err != nil {
			return nil, err
		}
		for _, article := range found {
			t.add(article)
		}
	}
	return t, nil
}

// readAnswers reads what the header file finds below the articles of above. One
// pass over the file misses an answer that arrived before the article it
// answers. So each further pass names all articles found, until none is new. Two
// passes are usual. After searchTime there is no further one.
func (s *service) readAnswers(ctx context.Context, view *reader.View, t *wholeThread) error {
	named := make(map[string]bool)
	var names []string
	name := func(id string) (added bool) {
		if added = !named[id]; added {
			named[id] = true
			names = append(names, id)
		}
		return added
	}
	for _, id := range t.above {
		name(id)
	}
	seen := make(map[int64]bool) // By history ID.
	for began := time.Now(); ; {
		hits, err := view.Thread(ctx, names, maxThreadHits)
		if err != nil {
			return err
		}
		hits = slices.DeleteFunc(hits, func(hit headerfile.Hit) bool { return seen[hit.ID] })
		if left := maxThreadRead - len(seen); len(hits) > left {
			hits, t.cut = hits[:left], true
		}
		for _, hit := range hits {
			seen[hit.ID] = true
		}
		found, err := s.lookUp(ctx, view, hits)
		if err != nil {
			return err
		}
		for _, article := range found {
			t.add(article)
		}
		more := false
		for _, member := range t.members() {
			more = name(member.MessageID) || more
		}
		if !more || t.cut {
			return nil
		}
		if time.Since(began) > searchTime {
			t.cut = true
			return nil
		}
	}
}

// readNearby reads what the menu of the group would have of the thread: the
// articles whose numbers are near that of one, as many as a menu has. More of
// them come after it if there are few before.
func (s *service) readNearby(ctx context.Context, view *reader.View, t *wholeThread, name string, article reader.Article) error {
	group, visible := view.Group(name)
	at := slices.IndexFunc(article.Groups, func(m articles.GroupMembership) bool { return m.Group == name })
	if !visible || at < 0 {
		return reader.ErrNoArticle
	}
	first := max(article.Groups[at].Number-maxMenu/2, 1)
	entries, err := listRanges(ctx, group, []userdb.Range{{First: first, Last: first + maxMenu - 1}})
	if err != nil {
		return err
	}
	found, err := s.readFound(ctx, len(entries), nil, func(ctx context.Context, i int) (reader.Article, error) {
		return group.Read(ctx, entries[i])
	})
	for _, article := range found {
		t.add(article)
	}
	return err
}
