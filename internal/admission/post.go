package admission

import (
	"context"
	"errors"
	"fmt"

	"gonn/internal/article"
	"gonn/internal/counters"
	"gonn/internal/groups"
	"gonn/internal/metadata"
)

var (
	errPostProhibited           = errors.New("posting is prohibited in one or more destinations")
	errReaderWithdrawalNotOwned = errors.New("target has no active ownership for this account")
	errReaderWithdrawalLookup   = errors.New("look up reader withdrawal key")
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
	Policy    groups.Policy
	// Moderates selects the moderated groups the account may approve posts
	// for.
	Moderates    groups.Policy
	PathIdentity string
	// Trace carries the posting host and the complaints address.
	Trace article.PostingTrace
	State State
}

// FilePost injects a reader's post and files it: it adds the posting
// headers, authorizes a withdrawal of the reader's own earlier post, checks
// the post against the settings and the reader's policy, reserves its
// Message-ID, and commits it. The caller finishes an accepted post with
// Finish.
func (a *Service) FilePost(ctx context.Context, request Post) (Article, Committed, error) {
	active := request.State
	reject := Committed{Result: counters.TransferRejected}
	deferPost := Committed{Result: counters.TransferDeferred}
	arrived := a.now()
	var withdrawal *readerWithdrawal
	authorizeWithdrawal := func(target string) ([32]byte, error) {
		key, owned, err := a.history.OwnedPostKey(ctx, target, request.AccountID, arrived)
		if err != nil {
			return [32]byte{}, fmt.Errorf("%w: %w", errReaderWithdrawalLookup, err)
		}
		if !owned {
			return [32]byte{}, errReaderWithdrawalNotOwned
		}
		withdrawal = &readerWithdrawal{target: target, key: key}
		return key, nil
	}
	post, err := article.InjectPost(request.Raw, request.PathIdentity, arrived, request.Trace, request.AccountID, authorizeWithdrawal)
	if errors.Is(err, errReaderWithdrawalLookup) {
		return Article{}, deferPost, err
	}
	if err != nil {
		return Article{}, reject, err
	}
	parsed := post.Parsed
	if err := validateArticle(active.Articles, len(post.Raw), parsed.PostedAt, arrived); err != nil {
		return Article{}, reject, err
	}
	if len(parsed.Newsgroups) > active.Articles.CrosspostLimit {
		return Article{}, reject, errors.New("post exceeds the crosspost limit")
	}
	var moderated []string
	for _, name := range parsed.Newsgroups {
		group, carried := active.Groups.Lookup(name)
		if !carried || !request.Policy.Match(name) {
			return Article{}, reject, errPostProhibited
		}
		if group.Moderated {
			moderated = append(moderated, name)
		}
	}
	if err := checkPostApproval(parsed, moderated, request.Moderates); err != nil {
		return Article{}, reject, err
	}
	destination, found := groups.SelectStorageDestination(active.Storage.Rules, parsed.Newsgroups)
	if !found {
		return Article{}, deferPost, errors.New("article storage has no matching rule")
	}
	if destination == "trash" {
		return Article{}, reject, errors.New("post has no retaining storage destination")
	}
	if !a.state.Admits() {
		return Article{}, deferPost, fmt.Errorf("admission is %s", a.state.State())
	}
	disposition, release := a.Offer(ctx, parsed.MessageID, true)
	switch disposition {
	case counters.TransferRefused:
		return Article{}, reject, errors.New("Message-ID is already known")
	case counters.TransferDeferred:
		return Article{}, deferPost, errors.New("Message-ID cannot currently be reserved")
	}
	defer release()
	incoming := Article{
		Parsed: parsed, Raw: post.Raw, Arrived: arrived, Filed: parsed.Newsgroups, Destination: destination,
		withdrawal: withdrawal,
		ownership: &metadata.PostOwnership{
			AccountID: request.AccountID, Key: post.Key,
			ExpiresAt: arrived.Add(active.Articles.OwnerWithdrawalWindow),
		},
	}
	committed, err := a.Commit(ctx, active, incoming)
	return incoming, committed, err
}

// checkPostApproval checks a post's Approved field against the moderated
// groups the post names and those the account moderates. A post to a
// moderated group needs the field, and any other post must not have it:
// its groups may be moderated at other sites.
func checkPostApproval(post article.Parsed, moderated []string, moderates groups.Policy) error {
	if len(post.Headers.Values("Approved")) == 0 {
		if len(moderated) != 0 {
			return errPostProhibited
		}
		return nil
	}
	if len(moderated) == 0 {
		return errors.New("Approved is only allowed in a post to a moderated group")
	}
	for _, name := range moderated {
		if !moderates.Match(name) {
			return fmt.Errorf("you do not moderate %s", name)
		}
	}
	if !article.ValidMailboxList(post.Headers.Get("Approved")) {
		return errors.New("invalid Approved header")
	}
	return nil
}
