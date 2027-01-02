package readerapi

import (
	"errors"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/reader"
)

var (
	// errNotCancellable is the one answer for an article of somebody else and
	// for one that is hidden, gone or unknown.
	errNotCancellable = &apiError{code: codeNotFound,
		text: "You have no article with this Message-ID that can be cancelled."}
	errModerated = &apiError{code: codeModerated,
		text: "The article is in a moderated group. Ask the moderator to cancel it."}
)

type cancelRequest struct {
	MessageID string `json:"messageId"`
}

// cancelArticle posts a cancel of the reader's own article. Its Message-ID is
// made from that of the article, so there is only one, however often the
// request comes.
func (s *service) cancelArticle(c *call, in cancelRequest) (nothing, error) {
	c.DB.Return()
	id, err := c.View.MessageID(localPart(c.Identity.AccountID(), "cancel", in.MessageID))
	if err != nil {
		return nothing{}, refusePost(err)
	}
	ctx, end := s.outlive(c)
	defer end()
	leave, err := s.posting.enter(ctx, id)
	if err != nil {
		return nothing{}, errPostUnavailable
	}
	defer leave()

	// Nobody but this account can have made such a Message-ID.
	if done, err := s.filed(ctx, id); err != nil {
		return nothing{}, postError(err)
	} else if done {
		return nothing{}, nil
	}
	found, err := c.View.Article(ctx, in.MessageID)
	if errors.Is(err, reader.ErrNoArticle) {
		return nothing{}, errNotCancellable
	}
	if err != nil {
		return nothing{}, err
	}
	if own, err := c.View.CanCancel(ctx, found.MessageID); err != nil {
		return nothing{}, err
	} else if !own {
		return nothing{}, errNotCancellable
	}
	parsed, err := article.Parse(found.Raw)
	if err != nil {
		return nothing{}, err
	}
	if err := c.checkCancelGroups(parsed.Newsgroups); err != nil {
		return nothing{}, err
	}
	cancel := draft{
		messageID: id, newsgroups: parsed.Newsgroups,
		// Other sites may compare it with the one of the article. It has
		// passed the same checks there.
		from:    parsed.Headers.Get("From"),
		subject: "cmsg cancel " + found.MessageID, control: "cancel " + found.MessageID,
		text: "The author has cancelled this article.",
	}
	_, err = s.readers.Post(ctx, c.Identity, reader.Post{Raw: cancel.raw(), Client: c.Client, FileBy: time.Now().Add(fileTime)})
	if err == nil {
		return nothing{}, nil
	}
	if _, valid := s.readers.View(c.Identity); !valid {
		return nothing{}, errNoSession
	}
	return nothing{}, postError(c.nameGroups(err, parsed.Newsgroups))
}

// checkCancelGroups refuses the cancel of an article in groups where the
// reader cannot post one: he may have lost a group since, or gonn would mail
// the cancel to a moderator.
func (c *call) checkCancelGroups(names []string) error {
	for _, name := range names {
		group, visible := c.View.Group(name)
		if !visible {
			return refuseGroup(name)
		}
		if group.Moderated {
			return errModerated
		}
	}
	return nil
}
