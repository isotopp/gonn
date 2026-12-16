package readerapi

import (
	"errors"
	"net/http"
	"time"

	"gonn/internal/article"
	"gonn/internal/reader"
)

var (
	// errNotCancellable is the one answer for an article of somebody else and
	// for one that is hidden, gone or unknown.
	errNotCancellable = &apiError{status: http.StatusNotFound, code: "not_found",
		text: "You have no article with this Message-ID that can be cancelled."}
	errModerated = &apiError{status: http.StatusForbidden, code: "moderated",
		text: "The article is in a moderated group. Ask the moderator to cancel it."}
)

type cancelRequest struct {
	MessageID string `json:"messageId"`
}

// cancelArticle posts a cancel of the reader's own article. Its Message-ID is
// made from that of the article, so there is only one, however often the
// request comes.
func (s *service) cancelArticle(c *call, in cancelRequest) (any, error) {
	c.DB.Return()
	id, err := c.View.MessageID(localPart(c.Identity.AccountID(), "cancel", in.MessageID))
	if err != nil {
		return nil, refusePost(err)
	}
	ctx, end := s.outlive(c)
	defer end()
	leave, err := s.posting.enter(ctx, id)
	if err != nil {
		return nil, errPostUnavailable
	}
	defer leave()

	// Nobody but this account can have made such a Message-ID.
	if done, err := s.readers.Filed(ctx, id); err != nil {
		return nil, postError(err)
	} else if done {
		return nil, nil
	}
	found, err := c.View.Article(ctx, in.MessageID)
	if errors.Is(err, reader.ErrNoArticle) {
		return nil, errNotCancellable
	}
	if err != nil {
		return nil, err
	}
	if own, err := c.View.CanCancel(ctx, found.MessageID); err != nil {
		return nil, err
	} else if !own {
		return nil, errNotCancellable
	}
	parsed, err := article.Parse(found.Raw)
	if err != nil {
		return nil, err
	}
	if err := c.checkCancelGroups(parsed.Newsgroups); err != nil {
		return nil, err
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
		return nil, nil
	}
	if _, valid := s.readers.View(c.Identity); !valid {
		return nil, errNoSession
	}
	return nil, postError(c.nameGroups(err, parsed.Newsgroups))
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
