package readerapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"gonn/internal/admission"
	"gonn/internal/article"
	"gonn/internal/nntpwire"
	"gonn/internal/postlimit"
	"gonn/internal/reader"
	"gonn/internal/submission"
	"gonn/internal/userdb"
)

const (
	// fileTime is the time to check and file a post, and to find out whether
	// it was filed. The disk may not answer at all.
	fileTime = time.Minute
	// maxSubject is the longest subject, in characters.
	maxSubject = 500
)

// postKey matches the keys of posts. At least 22 characters have room for
// 128 random bits in base64.
var postKey = regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`)

// retryPostAfter is when to try again after a failure of the server, such as
// a full disk, in seconds.
const retryPostAfter = 60

var (
	errNoPostIdentity = &apiError{status: http.StatusForbidden, code: "no_post_identity",
		text: "Set your name and address for posts first."}
	errAnswerByMail = &apiError{status: http.StatusForbidden, code: "answer_by_mail",
		text: "The author asks for answers by mail. To answer in public, name the groups."}
	errNothingToAnswer = &apiError{status: http.StatusNotFound, code: "not_found", text: "The article to answer is not here."}
	errKeyUsed         = &apiError{status: http.StatusConflict, code: "key_used",
		text: "Another post was already sent with this key. To send this one as well, use a new key."}
	errUnconfirmed = &apiError{status: http.StatusConflict, code: "unconfirmed",
		text: "It is not known whether the moderator got the post. To send it once more, use a new key."}
	errPostUnavailable = &apiError{status: http.StatusServiceUnavailable, code: "unavailable",
		text: "Posting is temporarily unavailable. Try again.", retryAfter: retryPostAfter, failure: true}
)

// postRequest is what a user posts.
type postRequest struct {
	// Key is a random one for each post. A post sent again has the same.
	Key string `json:"key"`
	// Answers is the Message-ID of the article that the post answers.
	Answers string `json:"answers"`
	// Groups can be missing in an answer, which then goes where the answered
	// article asks for it.
	Groups     []string `json:"groups"`
	FollowupTo []string `json:"followupTo"`
	Subject    string   `json:"subject"`
	Text       string   `json:"text"`
}

// postResult is the answer to an accepted post.
type postResult struct {
	MessageID string `json:"messageId"`
	// Result is "filed", or "mailed" for a post that waits for a moderator.
	Result userdb.PostState `json:"result"`
}

// check refuses what needs no look at anything else.
func (p postRequest) check() error {
	switch {
	case !postKey.MatchString(p.Key):
		return badRequest("key must be random, with 22 to 64 letters, digits, _ and -.")
	case strings.TrimSpace(p.Subject) == "":
		return badRequest("The subject is empty.")
	case utf8.RuneCountInString(p.Subject) > maxSubject:
		return badRequest("The subject has more than " + strconv.Itoa(maxSubject) + " characters.")
	case strings.ContainsFunc(p.Subject, func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp) }):
		return badRequest("The subject has a line break or a control character.")
	case strings.TrimSpace(cleanText(p.Text)) == "":
		return badRequest("The text is empty.")
	case p.Groups == nil && p.Answers == "", p.Groups != nil && len(p.Groups) == 0:
		return badRequest("groups must name at least one group.")
	}
	return nil
}

// maxPost is how large the body of a request to post may be: JSON writes each
// quotation mark, backslash and line feed of the text as two bytes, and the
// other fields need some room.
func (s *service) maxPost() int64 { return 2*int64(s.readers.MaxArticleBytes()) + 64<<10 }

// postArticle posts an article, once for each key.
//
// The Message-ID is made from the key, so a post that is sent again would be
// the same article. The note of it in the user's database gives it the first
// one's answer, also where no article is filed, and tells another text with
// the same key apart. The note can be lost in a power failure, but a filed
// article is then still found by its Message-ID.
func (s *service) postArticle(c *call, in postRequest) (any, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	settings, err := c.DB.Settings(c.Context())
	if err != nil {
		return nil, err
	}
	// Filing waits for the disk and a mail for its server. None of it keeps
	// the database from others.
	c.DB.Return()
	id, err := c.View.MessageID(localPart(c.Identity.AccountID(), "post", in.Key))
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

	content, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	note := userdb.SentPost{MessageID: id, Content: sha256.Sum256(content)}
	if earlier, err := s.earlierAnswer(ctx, c, note); err != nil || earlier != nil {
		return earlier, err
	}
	article, err := c.draft(ctx, in, settings[postIdentitySetting])
	if err != nil {
		return nil, err
	}
	article.messageID = id
	note.State = userdb.PostFiling
	for _, name := range article.newsgroups {
		if group, _ := c.View.Group(name); group.Moderated {
			note.State = userdb.PostMailing
			article.sevenBit = true
		}
	}
	// Without the note, a filed post is still found when it is sent again,
	// but not a mailed one.
	if err := s.keepSentPost(ctx, c, note); err != nil && note.State == userdb.PostMailing {
		return nil, err
	}

	posted, err := s.readers.Post(ctx, c.Identity, reader.Post{Raw: article.raw(), Client: c.Client, FileBy: time.Now().Add(fileTime)})
	if err == nil {
		note.State = userdb.PostFiled
		if posted.ToModerator {
			note.State = userdb.PostMailed
		}
		_ = s.keepSentPost(ctx, c, note)
		return postResult{id, note.State}, nil
	}
	if failed, ok := errors.AsType[*submission.Error](err); ok && failed.MaybeSent {
		note.State = userdb.PostUnconfirmed
		_ = s.keepSentPost(ctx, c, note)
		return nil, errUnconfirmed
	}
	maybeFiled := false
	if refused, ok := errors.AsType[*reader.PostError](err); ok && refused.Temporary {
		// It can be filed, but not be on disk yet.
		filed, lookup := s.filed(ctx, id)
		maybeFiled = filed || lookup != nil
	}
	if maybeFiled {
		note.State = userdb.PostFiling
		_ = s.keepSentPost(ctx, c, note)
	} else {
		// So the corrected post can have the same key.
		s.forgetSentPost(ctx, c, id)
	}
	if _, valid := s.readers.View(c.Identity); !valid {
		return nil, errNoSession
	}
	return nil, postError(c.nameGroups(err, article.newsgroups))
}

// earlierAnswer gives the answer to a post that was sent before, or nil if the
// post has to be made, now or once more.
func (s *service) earlierAnswer(ctx context.Context, c *call, note userdb.SentPost) (*postResult, error) {
	earlier, again, err := s.sentPost(ctx, c, note.MessageID)
	if err != nil {
		return nil, err
	}
	filed := earlier.State == userdb.PostFiled
	if !again || earlier.State != userdb.PostFiled && earlier.State != userdb.PostMailed {
		filed, err = s.filed(ctx, note.MessageID)
	}
	if again && earlier.Content != note.Content && (filed || err != nil || earlier.State != userdb.PostFiling) {
		return nil, errKeyUsed
	}
	switch {
	case err != nil:
		return nil, postError(err)
	case earlier.State == userdb.PostMailed, filed && (earlier.State == userdb.PostMailing || earlier.State == userdb.PostUnconfirmed):
		// In the second case the moderator has got and published it.
		note.State = userdb.PostMailed
	case filed:
		note.State = userdb.PostFiled
	case earlier.State == userdb.PostUnconfirmed:
		return nil, errUnconfirmed
	case earlier.State == userdb.PostMailing:
		// gonn ended while it was mailed.
		note.State = userdb.PostUnconfirmed
		_ = s.keepSentPost(ctx, c, note)
		return nil, errUnconfirmed
	default:
		return nil, nil
	}
	if note.State != earlier.State {
		_ = s.keepSentPost(ctx, c, note)
	}
	return &postResult{note.MessageID, note.State}, nil
}

// filed reports whether an article with the Message-ID was filed, and is on
// disk.
func (s *service) filed(ctx context.Context, id string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, fileTime)
	defer cancel()
	return s.readers.Filed(ctx, id)
}

// draft makes the article of a request, but for its Message-ID.
func (c *call) draft(ctx context.Context, in postRequest, identity json.RawMessage) (draft, error) {
	if identity == nil {
		return draft{}, errNoPostIdentity
	}
	var from postIdentity
	if err := json.Unmarshal(identity, &from); err != nil {
		return draft{}, err
	}
	d := draft{from: from.mailbox(), subject: strings.TrimSpace(in.Subject), newsgroups: in.Groups, followupTo: in.FollowupTo, text: in.Text}
	if in.Answers != "" {
		answered, err := c.View.Article(ctx, in.Answers)
		if errors.Is(err, reader.ErrNoArticle) {
			return draft{}, errNothingToAnswer
		}
		if err != nil {
			return draft{}, err
		}
		parsed, err := article.Parse(answered.Raw)
		if err != nil {
			return draft{}, err
		}
		d.references = followUpReferences(parsed.Headers.Get("References"), answered.MessageID)
		if d.newsgroups == nil {
			d.newsgroups = parsed.Newsgroups
			if wanted := strings.TrimSpace(parsed.Headers.Get("Followup-To")); strings.EqualFold(wanted, "poster") {
				return draft{}, errAnswerByMail
			} else if wanted != "" {
				d.newsgroups = groupList(wanted)
			}
		}
	}
	if err := c.checkGroups("groups", d.newsgroups); err != nil {
		return draft{}, err
	}
	if len(d.followupTo) == 1 && d.followupTo[0] == "poster" {
		return d, nil
	}
	return d, c.checkGroups("followupTo", d.followupTo)
}

// checkGroups refuses a list with a group twice, or with one that the reader
// does not see. So no name in the list can be anything but that of a group.
func (c *call) checkGroups(field string, names []string) error {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if _, visible := c.View.Group(name); !visible {
			return refuseGroup(name)
		}
		if seen[name] {
			return badRequest(field + " has " + name + " twice.")
		}
		seen[name] = true
	}
	return nil
}

// refuseGroup is the one answer for a group that is hidden and one that does
// not exist.
func refuseGroup(name string) *apiError {
	if len(name) > 100 {
		name = strings.ToValidUTF8(name[:100], "") + "…"
	}
	return &apiError{status: http.StatusForbidden, code: "group_refused", text: "Posting is prohibited in " + name + "."}
}

// groupList gives the names in the value of Newsgroups or Followup-To, each
// once.
func groupList(value string) []string {
	var names []string
	for name := range strings.SplitSeq(value, ",") {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// nameGroups names the group in the error of a post that was refused because
// the reader lost a group meanwhile.
func (c *call) nameGroups(err error, names []string) error {
	if errors.Is(err, admission.ErrPostProhibited) {
		if err := c.checkGroups("groups", names); err != nil {
			return err
		}
	}
	return err
}

// postError is the answer to an error of the reader core. The text is the
// one NNRP gives.
func postError(err error) error {
	if _, ok := errors.AsType[*apiError](err); ok {
		return err
	}
	refused, ok := errors.AsType[*reader.PostError](err)
	if !ok {
		return err
	}
	if refused.Temporary {
		return errPostUnavailable
	}
	reply := refusePost(refused)
	if over, ok := errors.AsType[*postlimit.Exceeded](err); ok {
		reply.status, reply.code = http.StatusTooManyRequests, "post_limit"
		reply.retryAfter = max(1, int((time.Until(over.Next)+time.Second-1)/time.Second))
		return reply
	}
	if errors.Is(err, nntpwire.ErrArticleTooLarge) {
		reply.status, reply.code = http.StatusRequestEntityTooLarge, "too_large"
		return reply
	}
	if errors.Is(err, admission.ErrPostProhibited) {
		reply.code = "group_refused"
		return reply
	}
	if failed, ok := errors.AsType[*submission.Error](err); ok && !errors.Is(err, submission.ErrEightBit) {
		switch failed.Step {
		case submission.StepWait, submission.StepConnect, submission.StepTLS, submission.StepLogin:
			ok = true
		default:
			ok = errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
		}
		if ok {
			reply.status, reply.code, reply.retryAfter, reply.failure = http.StatusServiceUnavailable, "mail_failed", retryPostAfter, true
		}
	}
	return reply
}

// refusePost makes a refusal with the text of err as a sentence.
func refusePost(err error) *apiError {
	text := err.Error()
	return &apiError{status: http.StatusForbidden, code: "post_refused", text: strings.ToUpper(text[:1]) + text[1:] + "."}
}

// localPart gives the left part of a Message-ID that is the same each time
// for an account and a word, which can be public. The account ID is the key
// of the hash and is secret, so the ID tells nobody which account it is, nor
// that two articles are of the same one.
func localPart(accountID, purpose, word string) string {
	mac := hmac.New(sha256.New, []byte(accountID))
	mac.Write([]byte(purpose + "\x00" + word))
	return strings.ToLower(base32.StdEncoding.EncodeToString(mac.Sum(nil)[:20]))
}

// outlive returns a context that does not end with the request, but when gonn
// stops. If the request's end ended a post, its moderator might have the mail
// without gonn knowing.
//
// The client waits for workTime. A mail to a moderator has the time of
// mail.timeout on top of fileTime. If all of it takes longer, the post goes
// on, and the user gets the answer when he sends it again.
func (s *service) outlive(c *call) (_ context.Context, end func()) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(c.Context()))
	go func() {
		select {
		case <-s.stopping:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// sentPost returns the note of an earlier attempt of a post, if there is one.
func (s *service) sentPost(ctx context.Context, c *call, id string) (post userdb.SentPost, found bool, err error) {
	err = s.borrow(ctx, c, func(ctx context.Context, db *userdb.DB) error {
		post, found, err = db.SentPost(ctx, id)
		return err
	})
	return post, found, err
}

// keepSentPost notes how far a post has come. The database logs a failure.
func (s *service) keepSentPost(ctx context.Context, c *call, post userdb.SentPost) error {
	return s.borrow(ctx, c, func(ctx context.Context, db *userdb.DB) error { return db.KeepSentPost(ctx, post) })
}

// forgetSentPost deletes the note of a post that was not accepted.
func (s *service) forgetSentPost(ctx context.Context, c *call, id string) {
	_ = s.borrow(ctx, c, func(ctx context.Context, db *userdb.DB) error { return db.RemoveSentPost(ctx, id) })
}

// borrow runs fn with the reader's database, which the call has returned. It
// does so also when gonn stops, for a short time.
func (s *service) borrow(ctx context.Context, c *call, fn func(context.Context, *userdb.DB) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noteTime)
	defer cancel()
	db, err := s.users.BorrowExisting(ctx, c.Identity.AccountID())
	if err != nil {
		return err
	}
	defer db.Return()
	return fn(ctx, db)
}

// attempts lets one post with a Message-ID wait for another one with it. The
// zero value is ready for use. Its lock is held for a moment only.
type attempts struct {
	mu   sync.Mutex
	busy map[string]chan struct{}
}

// enter waits until nobody else posts under id, but no longer than workTime,
// when the client has gone, or the end of ctx. The caller calls leave when its
// attempt has ended.
func (a *attempts) enter(ctx context.Context, id string) (leave func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, workTime)
	defer cancel()
	for {
		a.mu.Lock()
		ended, busy := a.busy[id]
		if !busy {
			if a.busy == nil {
				a.busy = make(map[string]chan struct{})
			}
			ended = make(chan struct{})
			a.busy[id] = ended
			a.mu.Unlock()
			return func() {
				a.mu.Lock()
				delete(a.busy, id)
				a.mu.Unlock()
				close(ended)
			}, nil
		}
		a.mu.Unlock()
		select {
		case <-ended:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
