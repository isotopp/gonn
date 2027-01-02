package admission

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/spamfilter"
)

var (
	// ErrPostProhibited refuses a post to a group that the site does not
	// carry or that the account may not use, or to a control group.
	ErrPostProhibited = errors.New("posting is prohibited in one or more destinations")

	errReaderWithdrawalNotOwned = errors.New("target has no active ownership for this account")
	errPostKnown                = errors.New("Message-ID is already known")
	errQuotesTooDeep            = fmt.Errorf("the post quotes more than %d levels deep; remove old quotations", articletext.MaxQuoteLevel)
)

type readerWithdrawal struct {
	target string
	key    [32]byte
}

// Post is a reader's post, with what the reader session read for it
// together: the account's group policies, the site's path identity, and the
// filing state. The session has already checked the reader's credentials.
type Post struct {
	Raw       []byte
	AccountID string
	// Account is the name of the account, for the operator.
	Account string
	Policy  groups.Policy
	// Moderates selects the moderated groups the account may approve posts
	// for.
	Moderates    groups.Policy
	PathIdentity string
	// Trace carries the posting host and the complaints address.
	Trace article.PostingTrace
	State State
}

// CheckedPost is a reader's post that passed CheckPost. It is either filed
// with FilePost or, if it needs approval, sent to a moderator.
type CheckedPost struct {
	// Proto is the post completed but not injected, as a moderator gets it.
	Proto article.Proto
	// Moderated is the leftmost moderated group of a post that names one and
	// is not approved. Its moderator gets the post (RFC 5537 section 3.5.1).
	// For a post to file it is the zero Group.
	Moderated groups.Group

	request Post
	arrived time.Time
	// allModerated says that the post names moderated groups only.
	allModerated bool
	// spam is what the filter found in a post that needs approval.
	spam        spamfilter.Verdict
	filed       []string
	destination string
}

// NeedsApproval reports whether the post goes to a moderator instead of
// being filed.
func (p CheckedPost) NeedsApproval() bool { return p.Moderated.Name != "" }

// CheckPost completes a reader's post and checks it against the settings
// and the reader's policy. It files and counts nothing. A post that needs
// approval has also passed the spam filter, and the caller reports what became of
// its mail with RecordForwarded or RecordForwardFailed. FilePost asks the filter
// about the others. An error comes with the
// disposition TransferRejected, or TransferDeferred for a local failure;
// without one the disposition is TransferWanted.
func (a *Service) CheckPost(ctx context.Context, request Post) (CheckedPost, counters.TransferDisposition, error) {
	active := request.State
	arrived := a.now()
	proto, err := article.CompletePost(request.Raw, request.PathIdentity, arrived)
	if err != nil {
		return CheckedPost{}, counters.TransferRejected, err
	}
	parsed := proto.Parsed
	if err := validateArticle(active.Articles, len(proto.Raw), parsed.PostedAt, arrived); err != nil {
		return CheckedPost{}, counters.TransferRejected, err
	}
	if len(parsed.Newsgroups) > active.Articles.CrosspostLimit {
		return CheckedPost{}, counters.TransferRejected, errors.New("post exceeds the crosspost limit")
	}
	var moderated []groups.Group
	for _, name := range parsed.Newsgroups {
		group, carried := active.Groups.Lookup(name)
		if !carried || groups.IsControlGroup(name) || !request.Policy.Match(name) {
			return CheckedPost{}, counters.TransferRejected, ErrPostProhibited
		}
		if group.Moderated {
			moderated = append(moderated, group)
		}
	}
	if articletext.Decode(proto.Raw, "").QuoteLevel() > articletext.MaxQuoteLevel {
		return CheckedPost{}, counters.TransferRejected, errQuotesTooDeep
	}
	needsApproval, err := checkPostApproval(parsed, moderated, request.Moderates)
	if err != nil {
		return CheckedPost{}, counters.TransferRejected, err
	}
	filed, destination, found := place(active.Storage.Rules, parsed, parsed.Newsgroups)
	if !found {
		return CheckedPost{}, counters.TransferDeferred, errors.New("article storage has no matching rule")
	}
	if destination == "trash" {
		return CheckedPost{}, counters.TransferRejected, errors.New("post has no retaining storage destination")
	}
	checked := CheckedPost{Proto: proto, request: request, arrived: arrived, filed: filed, destination: destination,
		allModerated: len(moderated) == len(parsed.Newsgroups)}
	if !needsApproval {
		return checked, counters.TransferWanted, nil
	}
	checked.Moderated = moderated[0]
	// The approved article comes back under this Message-ID, so an ID that
	// is taken can never be published. The ID is not reserved: nothing is
	// filed under it now.
	known, err := a.history.KnownForOffer(ctx, parsed.MessageID, arrived)
	if err != nil {
		return CheckedPost{}, counters.TransferDeferred, err
	}
	if known {
		return CheckedPost{}, counters.TransferRejected, errPostKnown
	}
	// The filter sees the post as if it were filed, so that a rule for the
	// posting host works here too. The moderator gets it without the trace.
	injected, err := proto.Inject(request.PathIdentity, request.Trace, request.AccountID, [32]byte{})
	if err != nil {
		return CheckedPost{}, counters.TransferRejected, err
	}
	spam, err := a.checkPostSpam(request, injected.Parsed, injected.Raw, arrived, checked.allModerated)
	if err != nil {
		return CheckedPost{}, counters.TransferRejected, err
	}
	// It does not count, whatever becomes of the mail: it comes back approved, and
	// counts then.
	a.spamSettled(parsed.MessageID, spam, decision{disposition: counters.TransferWanted})
	checked.spam = spam
	return checked, counters.TransferWanted, nil
}

// FilePost injects a checked post that needs no approval and files it: it
// authorizes a withdrawal of the reader's own earlier post, adds the posting
// headers, reserves the Message-ID, asks the spam filter, and commits the article. The caller
// finishes an accepted post with Finish.
func (a *Service) FilePost(ctx context.Context, post CheckedPost) (Article, Committed, error) {
	request, active, arrived := post.request, post.request.State, post.arrived
	reject := Committed{Result: counters.TransferRejected}
	deferPost := Committed{Result: counters.TransferDeferred}
	var withdrawal *readerWithdrawal
	var key [32]byte
	if target := post.Proto.Target; target != "" {
		var owned bool
		var err error
		key, owned, err = a.history.OwnedPostKey(ctx, target, request.AccountID, arrived)
		if err != nil {
			return Article{}, deferPost, fmt.Errorf("look up reader withdrawal key: %w", err)
		}
		if !owned {
			return Article{}, reject, errReaderWithdrawalNotOwned
		}
		withdrawal = &readerWithdrawal{target: target, key: key}
	}
	injected, err := post.Proto.Inject(request.PathIdentity, request.Trace, request.AccountID, key)
	if err != nil {
		return Article{}, reject, err
	}
	parsed := injected.Parsed
	// Once more, with the fields the injection added.
	if err := validateArticle(active.Articles, len(injected.Raw), parsed.PostedAt, arrived); err != nil {
		return Article{}, reject, err
	}
	if !a.state.Admits() {
		why := a.state.Snapshot()
		return Article{}, deferPost, fmt.Errorf("admission is %s: %s", why.State, why.Reason)
	}
	// A post is no peer's offer, so its deferral is not counted as one.
	disposition, release, _ := a.offer(ctx, parsed.MessageID, true)
	switch disposition {
	case counters.TransferRefused:
		a.inbound.Record(counters.TransferRefused, 0)
		return Article{}, reject, errPostKnown
	case counters.TransferDeferred:
		return Article{}, deferPost, errors.New("Message-ID cannot currently be reserved")
	}
	defer release()
	// Last, so that the filter sees and counts only what would be filed.
	spam, err := a.checkPostSpam(request, parsed, injected.Raw, arrived, post.allModerated)
	if err != nil {
		return Article{}, reject, err
	}
	incoming := Article{
		Parsed: parsed, Raw: injected.Raw, Arrived: arrived, Filed: post.filed, Destination: post.destination,
		withdrawal: withdrawal,
		ownership: &articles.PostOwnership{
			AccountID: request.AccountID, Key: injected.Key,
			ExpiresAt: arrived.Add(active.Articles.OwnerWithdrawalWindow),
		},
	}
	committed, err := a.Commit(ctx, active, incoming)
	a.postSpamSettled(request.Account, parsed.MessageID, spam, committed.Result)
	return incoming, committed, err
}

// Known reports whether an article was filed under a Message-ID, also if it is
// gone since, or a post with it is still owned. CheckPost and FilePost refuse a
// post with such an ID.
func (a *Service) Known(ctx context.Context, messageID string) (bool, error) {
	return a.history.KnownForOffer(ctx, messageID, a.now())
}

// checkPostApproval checks a post's Approved field against the moderated
// groups the post names and those the account moderates. A post to a
// moderated group without the field needs approval, and any other post must
// not have the field: its groups may be moderated at other sites.
func checkPostApproval(post article.Parsed, moderated []groups.Group, moderates groups.Policy) (needsApproval bool, err error) {
	if len(post.Headers.Values("Approved")) == 0 {
		return len(moderated) != 0, nil
	}
	if len(moderated) == 0 {
		return false, errors.New("Approved is only allowed in a post to a moderated group")
	}
	for _, group := range moderated {
		if !moderates.Match(group.Name) {
			return false, fmt.Errorf("you do not moderate %s", group.Name)
		}
	}
	if !article.ValidMailboxList(post.Headers.Get("Approved")) {
		return false, errors.New("invalid Approved header")
	}
	return false, nil
}
