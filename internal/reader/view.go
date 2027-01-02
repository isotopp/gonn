package reader

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"math"
	"os"
	"slices"
	"strconv"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/spool"
)

// ErrNoArticle is the error for an article that is not there, or that the
// view does not show.
var ErrNoArticle = errors.New("no such article")

// ErrUnreadable is the error for an article that should be there, but that the
// disk does not give. Others may be readable.
var ErrUnreadable = errors.New("article cannot be read")

// View is what one account may see, under the settings of one moment. Get a
// new one for each request. All groups and articles are reached through it,
// so none is reached that the account may not see.
type View struct {
	service  *Service
	settings Settings
	policy   groups.Policy
	// accountID is empty for the view of no account.
	accountID string
}

// View returns what identity may see now, or false if it is no longer
// valid.
func (s *Service) View(identity Identity) (*View, bool) {
	settings := s.current()
	account, ok := settings.account(identity)
	if !ok {
		return nil, false
	}
	settings.Catalogue = settings.Catalogue.WithOwn(s.ownGroups(settings)...)
	return &View{service: s, settings: settings, policy: account.policy, accountID: account.AccountID}, true
}

// ownGroups returns the own groups that the site has now. groups.Spam is there
// whatever the modes of the filter are, since copies can be there from before.
func (s *Service) ownGroups(settings Settings) []string {
	var own []string
	active := s.storage.Active()
	if settings.Junk && admission.NoRoomFor(groups.Junk, settings.Catalogue, active) == nil {
		own = append(own, groups.Junk)
	}
	if admission.NoRoomFor(groups.Spam, settings.Catalogue, active) == nil {
		own = append(own, groups.Spam)
	}
	return own
}

var everyGroup, _ = groups.Compile("*")

// FullView returns the view of every carried group and control group, for the feeds. It
// is without the own groups, and belongs to no account.
func (s *Service) FullView() *View {
	return &View{service: s, settings: s.current(), policy: everyGroup}
}

// Motd returns the message of the day.
func (v *View) Motd() Motd { return v.settings.Motd }

// Moderators returns the moderators list.
func (v *View) Moderators() moderators.List { return v.settings.Moderators }

// Groups yields the visible groups, sorted by name.
func (v *View) Groups() iter.Seq[Group] {
	return func(yield func(Group) bool) {
		for _, group := range v.settings.Catalogue.ReadableEntries(v.policy) {
			if !yield(Group{Group: group, view: v}) {
				return
			}
		}
	}
}

// Group returns a group, or false if it is not carried or not visible,
// which are not told apart.
func (v *View) Group(name string) (Group, bool) {
	group, visible := v.settings.Catalogue.Readable(v.policy, name)
	if !visible {
		return Group{}, false
	}
	return Group{Group: group, view: v}, true
}

// Group is a visible group of a View, with its catalogue entry.
type Group struct {
	groups.Group
	view *View
}

// Posting says what becomes of a post to a group.
type Posting uint8

const (
	// PostingOpen groups take posts directly.
	PostingOpen Posting = iota
	// PostingModerated groups are moderated, and the site mails posts to
	// their moderators.
	PostingModerated
	// PostingClosed groups are moderated, and the site cannot forward
	// posts to their moderators, so that only the moderators can post
	// there. The control groups and the own groups are closed too, to everybody.
	PostingClosed
)

// Posting returns the group's posting status.
func (g Group) Posting() Posting {
	if _, carried := g.view.settings.Catalogue.Lookup(g.Name); !carried || groups.IsControlGroup(g.Name) {
		return PostingClosed
	}
	if !g.Moderated {
		return PostingOpen
	}
	if _, err := g.view.settings.moderatorAddress(g.Name); err != nil {
		return PostingClosed
	}
	return PostingModerated
}

// Watermarks returns the group's lowest and highest article numbers. It is
// cheaper than Summary.
func (g Group) Watermarks(ctx context.Context) (articles.GroupWatermarks, error) {
	return g.view.service.articles.GroupWatermarks(ctx, g.Name)
}

// Summary returns the group's article numbers with their count.
func (g Group) Summary(ctx context.Context) (articles.GroupSummary, error) {
	return g.view.service.articles.GroupSummary(ctx, g.Name)
}

// Walk calls visit for the group's articles from number first to last, in
// order. It reads them in batches and holds nothing open between them. An
// error from visit ends it.
func (g Group) Walk(ctx context.Context, first, last int64, visit func(articles.GroupArticle) error) error {
	const batch = 128
	for first <= last {
		page, err := g.view.service.articles.GroupArticles(ctx, g.Name, first, last, batch)
		if err != nil {
			return err
		}
		for _, entry := range page {
			if err := visit(entry); err != nil {
				return err
			}
		}
		if len(page) < batch || page[len(page)-1].Number >= last {
			return nil
		}
		first = page[len(page)-1].Number + 1
	}
	return nil
}

// Next returns the group's first article after number.
func (g Group) Next(ctx context.Context, number int64) (articles.GroupArticle, bool, error) {
	page, err := g.view.service.articles.GroupArticles(ctx, g.Name, number+1, math.MaxInt64, 1)
	if err != nil || len(page) == 0 {
		return articles.GroupArticle{}, false, err
	}
	return page[0], true, nil
}

// Previous returns the group's last article before number.
func (g Group) Previous(ctx context.Context, number int64) (articles.GroupArticle, bool, error) {
	return g.view.service.articles.PreviousGroupArticle(ctx, g.Name, number)
}

// Article reads the article with a number in the group, or returns
// ErrNoArticle.
func (g Group) Article(ctx context.Context, number int64) (Article, error) {
	found, err := g.view.service.articles.GroupArticles(ctx, g.Name, number, number, 1)
	if err != nil {
		return Article{}, err
	}
	if len(found) == 0 {
		return Article{}, ErrNoArticle
	}
	return g.Read(ctx, found[0])
}

// Read reads the article of an entry that Walk, Next or Previous gave. It
// returns ErrNoArticle if the entry has gone since.
func (g Group) Read(ctx context.Context, entry articles.GroupArticle) (Article, error) {
	return g.view.read(ctx, entry.MessageID, func(memberships []articles.GroupMembership) bool {
		// The article may have expired since, and its Message-ID been filed
		// again. Check that it still has this number.
		return slices.Contains(memberships, articles.GroupMembership{Group: g.Name, Number: entry.Number})
	})
}

// Article reads an article by its Message-ID. It returns ErrNoArticle also
// for one that is in no visible group.
func (v *View) Article(ctx context.Context, messageID string) (Article, error) {
	return v.read(ctx, messageID, func(visible []articles.GroupMembership) bool { return len(visible) != 0 })
}

// Numbers returns the visible groups an article is in, with its numbers, or
// nothing if Article would not find it. It does not read the article, so it
// does not notice a damaged one.
func (v *View) Numbers(ctx context.Context, messageID string) ([]articles.GroupMembership, error) {
	token, visible, err := v.locate(ctx, messageID)
	if err != nil || len(visible) == 0 || v.service.storage.Active().Overwritten(token) {
		return nil, err
	}
	return visible, nil
}

// MessageID returns the Message-ID with a left part that this site gives to a
// post. Its error, for a site without a proper name, is fit for the poster.
func (v *View) MessageID(left string) (string, error) {
	return article.SiteMessageID(left, v.settings.PathIdentity)
}

// CanCancel reports whether the account posted an article here and may still
// cancel it. After the time for that, gonn no longer knows who posted it.
func (v *View) CanCancel(ctx context.Context, messageID string) (bool, error) {
	if v.accountID == "" {
		return false, nil
	}
	return v.service.admission.OwnsPost(ctx, messageID, v.accountID)
}

// locate finds the record of an article and the visible groups it is in.
func (v *View) locate(ctx context.Context, messageID string) (spool.Token, []articles.GroupMembership, error) {
	indexed, err := v.service.articles.IndexedArticle(ctx, messageID)
	if err != nil {
		return spool.Token{}, nil, err
	}
	return indexed.Token, slices.DeleteFunc(indexed.Memberships, func(m articles.GroupMembership) bool {
		_, ok := v.Group(m.Group)
		return !ok
	}), nil
}

// read reads an article if shown accepts its visible groups.
func (v *View) read(ctx context.Context, messageID string, shown func(visible []articles.GroupMembership) bool) (Article, error) {
	token, visible, err := v.locate(ctx, messageID)
	if err != nil {
		return Article{}, err
	}
	if !shown(visible) {
		return Article{}, ErrNoArticle
	}
	raw, err := v.service.storage.ReadArticle(token)
	if err != nil && !errors.Is(err, os.ErrClosed) { // Closed is the whole buffer.
		err = fmt.Errorf("%w: %s: %w", ErrUnreadable, messageID, err)
	}
	if err != nil {
		return Article{}, err
	}
	if raw == nil {
		return Article{}, ErrNoArticle
	}
	return Article{MessageID: messageID, Raw: raw, Groups: visible, pathIdentity: v.settings.PathIdentity}, nil
}

// Article is a stored article as a View shows it.
type Article struct {
	MessageID string
	// Raw is the article as stored. Its Xref may be another site's;
	// Header replaces it.
	Raw []byte
	// Groups are the visible groups the article is in, with its numbers.
	Groups []articles.GroupMembership

	pathIdentity string
}

// Source returns the article with the header that Header returns. It is what
// ARTICLE gives over NNRP.
func (a Article) Source() []byte {
	_, body, _ := bytes.Cut(a.Raw, []byte("\r\n\r\n"))
	return slices.Concat(a.Header(), []byte("\r\n"), body)
}

// Header returns the encoded header lines, each with its CRLF, with a
// remote Xref and its continuations replaced by one of the visible groups.
func (a Article) Header() []byte {
	crlf := []byte("\r\n")
	headers, _, _ := bytes.Cut(a.Raw, []byte("\r\n\r\n"))
	result := make([]byte, 0, len(headers)+len(a.pathIdentity))
	skip := false
	for line := range bytes.SplitSeq(headers, crlf) {
		kind, _ := article.EncodedHeader(line)
		if kind != article.HeaderContinuation {
			skip = kind == article.HeaderXref
		}
		if !skip {
			result = append(result, line...)
			result = append(result, crlf...)
		}
	}

	result = append(result, "Xref: "...)
	result = append(result, a.pathIdentity...)
	column := len("Xref: ") + len(a.pathIdentity)
	for _, membership := range a.Groups {
		number := strconv.FormatInt(membership.Number, 10)
		width := len(membership.Group) + 1 + len(number)
		if column+1+width > 78 {
			result = append(result, crlf...)
			column = 0
		}
		result = append(result, ' ')
		result = append(result, membership.Group...)
		result = append(result, ':')
		result = append(result, number...)
		column += 1 + width
	}
	return append(result, crlf...)
}
