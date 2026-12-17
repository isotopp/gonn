package articlestest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"gonn/internal/articles"
	"gonn/internal/spool"
)

// Model is the side of a comparison that says what the answers must be: an
// article store in memory, written to be plainly right. It keeps its articles
// in a list in filing order and answers every question by reading the list.
func Model() Side {
	m := newModel()
	return Side{Name: "model", Open: func(context.Context) (Store, error) { return m, nil }}
}

func newModel() *model {
	return &model{marks: map[string]int64{}, owners: map[string]PostOwnership{}, metabufs: map[string]metabuf{}}
}

type model struct {
	entries []*entry // in filing order, so with rising IDs
	lastID  int64
	// marks are the highest number given out in each group. They stay when
	// the article goes.
	marks    map[string]int64
	owners   map[string]PostOwnership
	metabufs map[string]metabuf
}

// entry is an article in history.
type entry struct {
	History
	id   int64
	body *body // nil without one, or once its reference is cleared
}

// body is the reference to a body, with its numbers in the groups it is filed
// in, in the order of Newsgroups.
type body struct {
	token     spool.Token
	groups    []articles.GroupMembership
	withdrawn bool
}

type metabuf struct {
	turn    MetabufTurn
	horizon int64
}

func (m *model) find(messageID string) *entry {
	for _, e := range m.entries {
		if e.MessageID == messageID {
			return e
		}
	}
	return nil
}

// available returns the entry of an article that can be read, or nil.
func (m *model) available(messageID string) *entry {
	if e := m.find(messageID); e != nil && e.body != nil && !e.body.withdrawn {
		return e
	}
	return nil
}

func (m *model) owned(messageID string, now time.Time) bool {
	owner, found := m.owners[messageID]
	return found && owner.ExpiresAt.After(now)
}

func (m *model) Record(ctx context.Context, article Article, apply func(Filing) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if article.MessageID == "" || article.PostedAt.IsZero() || article.ArrivedAt.IsZero() {
		return errors.New("history without an ID or a date")
	}
	if m.find(article.MessageID) != nil || m.owned(article.MessageID, article.ArrivedAt) {
		return errKnown
	}
	filed := &entry{History: article.History, id: m.lastID + 1}
	marks := maps.Clone(m.marks)
	if article.Body != nil {
		if !validGroups(article.Body) {
			return errors.New("invalid groups")
		}
		filed.body = &body{token: article.Body.Token}
		for _, group := range article.Body.Newsgroups {
			if slices.Contains(article.Body.FiledGroups, group) {
				marks[group]++
				filed.body.groups = append(filed.body.groups, articles.GroupMembership{Group: group, Number: marks[group]})
			}
		}
	}
	m.entries = append(m.entries, filed)
	f := modelFiling{model: m, owners: maps.Clone(m.owners)}
	if err := apply(&f); err != nil {
		for _, withdrawn := range f.withdrawn {
			withdrawn.withdrawn = false
		}
		m.entries = m.entries[:len(m.entries)-1]
		return err
	}
	m.lastID, m.marks, m.owners = filed.id, marks, f.owners
	return nil
}

// validGroups reports whether the groups of a body are all different, and
// those it is filed in are some of them.
func validGroups(body *BodyMetadata) bool {
	different := func(groups []string) bool {
		return len(slices.Compact(slices.Sorted(slices.Values(groups)))) == len(groups)
	}
	return len(body.FiledGroups) > 0 && different(body.Newsgroups) && different(body.FiledGroups) &&
		!slices.ContainsFunc(body.FiledGroups, func(group string) bool { return !slices.Contains(body.Newsgroups, group) })
}

// modelFiling changes the model at once and notes how to undo it.
type modelFiling struct {
	model     *model
	owners    map[string]PostOwnership // those of the model once the filing is done
	withdrawn []*body
}

func (f *modelFiling) Token(id string) (spool.Token, error) {
	return f.model.Token(context.Background(), id)
}

func (f *modelFiling) Withdraw(id string) error {
	if e := f.model.available(id); e != nil {
		e.body.withdrawn = true
		f.withdrawn = append(f.withdrawn, e.body)
	}
	return nil
}

func (f *modelFiling) RecordOwner(history History, owner PostOwnership) error {
	if owner.AccountID == "" || !owner.ExpiresAt.After(history.ArrivedAt) {
		return errors.New("no account, or a deadline that has passed")
	}
	if old, found := f.owners[history.MessageID]; found && old.ExpiresAt.After(history.ArrivedAt) {
		return errKnown
	}
	f.owners[history.MessageID] = owner
	return nil
}

func (f *modelFiling) OwnedPostKey(id, accountID string, now time.Time) ([32]byte, bool, error) {
	return ownedPostKey(f.owners, id, accountID, now)
}

func ownedPostKey(owners map[string]PostOwnership, id, accountID string, now time.Time) ([32]byte, bool, error) {
	owner, found := owners[id]
	if !found || owner.AccountID != accountID || !owner.ExpiresAt.After(now) {
		return [32]byte{}, false, nil
	}
	return owner.Key, true, nil
}

func (m *model) Known(_ context.Context, messageID string) (bool, error) {
	return m.find(messageID) != nil, nil
}

func (m *model) KnownForOffer(_ context.Context, messageID string, now time.Time) (bool, error) {
	return m.find(messageID) != nil || m.owned(messageID, now), nil
}

func (m *model) Token(_ context.Context, messageID string) (spool.Token, error) {
	if e := m.available(messageID); e != nil {
		return e.body.token, nil
	}
	return spool.Token{}, spool.ErrUnavailable
}

func (m *model) IndexedArticle(_ context.Context, messageID string) (IndexedArticle, error) {
	if e := m.available(messageID); e != nil {
		return IndexedArticle{Token: e.body.token, Memberships: slices.Clone(e.body.groups)}, nil
	}
	return IndexedArticle{}, nil
}

func (m *model) OwnedPostKey(_ context.Context, messageID, accountID string, now time.Time) ([32]byte, bool, error) {
	return ownedPostKey(m.owners, messageID, accountID, now)
}

// ArrivalsSince returns everything in one page.
func (m *model) ArrivalsSince(_ context.Context, since time.Time, _ int64, _ int) (arrivals []Arrival, next int64, err error) {
	for _, e := range slices.Backward(m.entries) {
		if e.body == nil || e.body.withdrawn || e.ArrivedAt.Before(since) {
			continue
		}
		arrival := Arrival{MessageID: e.MessageID, Token: e.body.token}
		for _, group := range e.body.groups {
			arrival.Groups = append(arrival.Groups, group.Group)
		}
		arrivals = append(arrivals, arrival)
	}
	return arrivals, 0, nil
}

// inGroup returns the articles of a group that can be read, by number. A
// number rises with the order of filing.
func (m *model) inGroup(name string) []GroupArticle {
	var list []GroupArticle
	for _, e := range m.entries {
		if e.body == nil || e.body.withdrawn {
			continue
		}
		for _, group := range e.body.groups {
			if group.Group == name {
				list = append(list, GroupArticle{Number: group.Number, MessageID: e.MessageID})
			}
		}
	}
	return list
}

func (m *model) GroupArticles(_ context.Context, group string, first, last int64, limit int) ([]GroupArticle, error) {
	list := slices.DeleteFunc(m.inGroup(group), func(a GroupArticle) bool { return a.Number < first || a.Number > last })
	return list[:min(len(list), limit)], nil
}

func (m *model) PreviousGroupArticle(_ context.Context, group string, before int64) (GroupArticle, bool, error) {
	for _, article := range slices.Backward(m.inGroup(group)) {
		if article.Number < before {
			return article, true, nil
		}
	}
	return GroupArticle{}, false, nil
}

func (m *model) GroupWatermarks(ctx context.Context, group string) (GroupWatermarks, error) {
	summary, err := m.GroupSummary(ctx, group)
	return summary.GroupWatermarks, err
}

func (m *model) GroupSummary(_ context.Context, group string) (GroupSummary, error) {
	list := m.inGroup(group)
	summary := GroupSummary{Count: int64(len(list))}
	summary.High = m.marks[group]
	if len(list) > 0 {
		summary.First = list[0].Number
	}
	return summary, nil
}

// inBuffer returns the entries with a reference to a buffer and an ID above
// after.
func (m *model) inBuffer(buffer [16]byte, after int64) []*entry {
	var list []*entry
	for _, e := range m.entries {
		if e.body != nil && e.body.token.BufferID == buffer && e.id > after {
			list = append(list, e)
		}
	}
	return list
}

func (m *model) CountBufferReferences(_ context.Context, buffer [16]byte) (int64, error) {
	return int64(len(m.inBuffer(buffer, 0))), nil
}

func (m *model) LastBufferReference(_ context.Context, buffer [16]byte) (int64, error) {
	if list := m.inBuffer(buffer, 0); len(list) > 0 {
		return list[len(list)-1].id, nil
	}
	return 0, nil
}

func (m *model) BufferReferencesAfter(_ context.Context, buffer [16]byte, after, last int64, limit int) ([]BufferReference, error) {
	var references []BufferReference
	for _, e := range m.inBuffer(buffer, after) {
		if e.id > last || len(references) == limit {
			break
		}
		references = append(references, BufferReference{
			HistoryID: e.id, MessageID: e.MessageID, PostedAt: e.PostedAt, Token: e.body.token, Unavailable: e.body.withdrawn,
		})
	}
	return references, nil
}

func (m *model) VisitBufferReferences(ctx context.Context, buffer [16]byte, visit func(BufferReference) error) error {
	references, _ := m.BufferReferencesAfter(ctx, buffer, 0, m.lastID, -1)
	for _, reference := range references {
		if err := visit(reference); err != nil {
			return err
		}
	}
	return nil
}

func (m *model) BufferArticlesAfter(_ context.Context, buffer [16]byte, after int64, limit int) ([]BufferArticle, error) {
	var list []BufferArticle
	for _, e := range m.inBuffer(buffer, after) {
		list = append(list, e.bufferArticle())
	}
	return list[:min(len(list), limit)], nil
}

func (m *model) NewestBufferArticle(_ context.Context, buffer [16]byte) (BufferArticle, bool, error) {
	if list := m.inBuffer(buffer, 0); len(list) > 0 {
		return list[len(list)-1].bufferArticle(), true, nil
	}
	return BufferArticle{}, false, nil
}

func (e *entry) bufferArticle() BufferArticle {
	return BufferArticle{HistoryID: e.id, Token: e.body.token, PostedAt: e.PostedAt, ArrivedAt: e.ArrivedAt}
}

func (m *model) ClearBodyReferences(_ context.Context, references []BufferReference) (int64, error) {
	var cleared int64
	for _, reference := range references {
		for _, e := range m.entries {
			if e.id == reference.HistoryID && e.body != nil && e.body.token == reference.Token {
				e.body = nil
				cleared++
			}
		}
	}
	return cleared, nil
}

// ClearOverwrittenReferences also raises the horizon of a metabuf that has a
// turn to the newest article cleared.
func (m *model) ClearOverwrittenReferences(ctx context.Context, name string, references []BufferReference) (int64, error) {
	if state, found := m.metabufs[name]; found {
		for _, reference := range references {
			state.horizon = max(state.horizon, reference.HistoryID)
		}
		m.metabufs[name] = state
	}
	return m.ClearBodyReferences(ctx, references)
}

func (m *model) MarkBufferUnavailable(_ context.Context, buffer [16]byte) error {
	for _, e := range m.inBuffer(buffer, 0) {
		e.body.withdrawn = true
	}
	return nil
}

func (m *model) MetabufTurn(_ context.Context, name string) (MetabufTurn, bool, error) {
	state, found := m.metabufs[name]
	return state.turn, found, nil
}

func (m *model) SetMetabufTurn(_ context.Context, name string, turn MetabufTurn) error {
	m.metabufs[name] = metabuf{turn: turn, horizon: m.metabufs[name].horizon}
	return nil
}

func (m *model) DeleteMetabufState(_ context.Context, name string) error {
	delete(m.metabufs, name)
	return nil
}

func (m *model) MetabufHorizon(_ context.Context, name string) (int64, error) {
	return m.metabufs[name].horizon, nil
}

func (m *model) HistoryArrival(_ context.Context, historyID int64) (time.Time, bool, error) {
	for _, e := range m.entries {
		if e.id == historyID {
			return e.ArrivedAt, true, nil
		}
	}
	return time.Time{}, false, nil
}

// PruneHistory forgets to the second what is due, while the real store forgets
// by the week.
func (m *model) PruneHistory(_ context.Context, cutoff time.Time) error {
	m.forget(func(e *entry) bool { return e.PostedAt.Before(cutoff) })
	return nil
}

// forget removes the entries without a body that are due.
func (m *model) forget(due func(*entry) bool) {
	m.entries = slices.DeleteFunc(m.entries, func(e *entry) bool { return e.body == nil && due(e) })
}

func (m *model) PruneOwnedPosts(_ context.Context, now time.Time) (int64, error) {
	before := len(m.owners)
	maps.DeleteFunc(m.owners, func(_ string, owner PostOwnership) bool { return !owner.ExpiresAt.After(now) })
	return int64(before - len(m.owners)), nil
}

func (m *model) Close() error { return nil }
