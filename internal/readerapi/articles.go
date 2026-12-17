package readerapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"gonn/internal/articles"
	"gonn/internal/articletext"
	"gonn/internal/reader"
	"gonn/internal/threads"
)

var (
	errUnknownCharset = &apiError{status: http.StatusBadRequest, code: "unknown_charset", text: "The character set is not known."}
	errNotAnImage     = &apiError{status: http.StatusBadRequest, code: "not_an_image", text: "Only a PNG, JPEG, GIF or WebP image can be shown. Get the attachment without inline."}
)

// groupNumber is an article's number in a group the reader may see.
type groupNumber struct {
	Group  string `json:"group"`
	Number int64  `json:"number"`
}

// articleInfo is the answer with an article.
type articleInfo struct {
	MessageID string        `json:"messageId"`
	Groups    []groupNumber `json:"groups"`
	// Answers is null if the article answers no other.
	Answers   *answered `json:"answers"`
	CanCancel bool      `json:"canCancel"`
	articletext.Article
}

// answered is the article that another one answers.
type answered struct {
	MessageID string `json:"messageId"`
	// Groups is empty if the article is not here. Whether it is only hidden
	// is not told.
	Groups []groupNumber `json:"groups"`
}

func (s *service) getArticle(c *call, _ none) (any, error) {
	found, err := c.article()
	if err != nil {
		return nil, err
	}
	return describeArticle(c, found)
}

func (s *service) getArticleByID(c *call, _ none) (any, error) {
	c.DB.Return()
	found, err := c.View.Article(c.Context(), c.PathValue("id"))
	if err != nil {
		return nil, err
	}
	return describeArticle(c, found)
}

// article reads the article that the group and number in the path name.
func (c *call) article() (reader.Article, error) {
	// These calls keep nothing for the user.
	c.DB.Return()
	group, visible := c.View.Group(c.PathValue("group"))
	number, err := strconv.ParseInt(c.PathValue("number"), 10, 64)
	if !visible || err != nil {
		return reader.Article{}, errNotFound
	}
	return group.Article(c.Context(), number)
}

// charset is the character set the request names for text that names none.
func (c *call) charset() (string, error) {
	name := c.URL.Query().Get("charset")
	if name != "" && !articletext.KnownCharset(name) {
		return "", errUnknownCharset
	}
	return name, nil
}

func describeArticle(c *call, found reader.Article) (any, error) {
	charset, err := c.charset()
	if err != nil {
		return nil, err
	}
	// The source has the Xref of the visible groups, and no other.
	info := articleInfo{MessageID: found.MessageID, Groups: groupNumbers(found.Groups), Article: articletext.Decode(found.Source(), charset)}
	if parent := threads.Parent(info.header("References"), info.header("In-Reply-To")); parent != "" {
		numbers, err := c.View.Numbers(c.Context(), parent)
		if err != nil {
			return nil, err
		}
		info.Answers = &answered{MessageID: parent, Groups: groupNumbers(numbers)}
	}
	if info.CanCancel, err = c.View.CanCancel(c.Context(), found.MessageID); err != nil {
		return nil, err
	}
	if info.CanCancel {
		info.CanCancel = c.checkCancelGroups(groupList(info.header("Newsgroups"))) == nil
	}
	body, err := json.Marshal(info)
	if err != nil {
		return nil, err
	}
	return data{contentType: "application/json", body: append(body, '\n')}, nil
}

// header is the value of the first header field of a name, or empty.
func (a articleInfo) header(name string) string {
	for _, header := range a.Headers {
		if strings.EqualFold(header.Name, name) {
			return header.Value
		}
	}
	return ""
}

func groupNumbers(memberships []articles.GroupMembership) []groupNumber {
	numbers := make([]groupNumber, len(memberships))
	for i, membership := range memberships {
		numbers[i] = groupNumber{membership.Group, membership.Number}
	}
	return numbers
}

// getPart gives an attachment to save, or with inline=1 an image to show.
// The type that the sender claims goes out only for such an image.
func (s *service) getPart(c *call, _ none) (any, error) {
	found, err := c.article()
	if err != nil {
		return nil, err
	}
	charset, err := c.charset()
	if err != nil {
		return nil, err
	}
	number, err := strconv.Atoi(c.PathValue("part"))
	if err != nil {
		return nil, errNotFound
	}
	part, content, ok := articletext.Attachment(found.Raw, charset, number)
	if !ok {
		return nil, errNotFound
	}
	result := data{contentType: "application/octet-stream", disposition: "attachment", body: content}
	if c.URL.Query().Get("inline") == "1" {
		if !isImage(part.Type, content) {
			return nil, errNotAnImage
		}
		result.contentType, result.disposition = part.Type, "inline"
	}
	result.disposition += fileNameParameters(downloadName(part.Name, number))
	return result, nil
}

// getSource gives the article as NNRP does.
func (s *service) getSource(c *call, _ none) (any, error) {
	found, err := c.article()
	if err != nil {
		return nil, err
	}
	// Without a character set the browser would guess one from the bytes.
	return data{contentType: "text/plain; charset=utf-8", body: found.Source()}, nil
}
