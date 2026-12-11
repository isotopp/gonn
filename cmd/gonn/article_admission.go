package main

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"gonn/internal/article"
	"gonn/internal/counters"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/nntpwire"
	"gonn/internal/site"
	"gonn/internal/sitefile"
	"gonn/internal/spool"
)

const metadataFilename = "metadata.sqlite"

type articleAdmission struct {
	server   *controlServer
	history  *metadata.Store
	rotation *metabufRotation
	mu       sync.Mutex
	pending  map[string]struct{}

	now func() time.Time
}

func openArticleAdmission(ctx context.Context, server *controlServer) (*articleAdmission, error) {
	dir := sitefile.Path(server.site, server.cfg.Paths.Storage)
	history, err := metadata.OpenWithOptions(ctx, filepath.Join(dir, metadataFilename), server.runtime.MetadataOptions())
	if err != nil {
		return nil, err
	}
	return &articleAdmission{
		server: server, history: history, rotation: newMetabufRotation(history), pending: make(map[string]struct{}),
		now: time.Now,
	}, nil
}

func (a *articleAdmission) close() error {
	return a.history.Close()
}

// offer checks history and prevents simultaneous transfers from filing the
// same ID. The caller owns the reservation until it has finished the transfer.
func (a *articleAdmission) offer(ctx context.Context, id string, reserve bool) (counters.TransferDisposition, func()) {
	disposition, release, _ := a.offerTransfer(ctx, id, reserve)
	return disposition, release
}

// offerTransfer is offer that also reports whether a deferral is due to
// another transfer of the same ID being in progress, rather than an error.
func (a *articleAdmission) offerTransfer(ctx context.Context, id string, reserve bool) (counters.TransferDisposition, func(), bool) {
	a.mu.Lock()
	_, pending := a.pending[id]
	if reserve && !pending {
		a.pending[id] = struct{}{}
	}
	a.mu.Unlock()
	if pending {
		return counters.TransferDeferred, nil, true
	}

	var release func()
	if reserve {
		release = func() {
			a.mu.Lock()
			delete(a.pending, id)
			a.mu.Unlock()
		}
	}
	known, err := a.history.KnownForOffer(ctx, id, a.now())
	if err != nil || known {
		if release != nil {
			release()
		}
		if err != nil {
			return counters.TransferDeferred, nil, false
		}
		a.server.inbound.Record(counters.TransferRefused, 0)
		return counters.TransferRefused, nil, false
	}
	return counters.TransferWanted, release, false
}

type intakeState struct {
	settings site.ArticleSettings
	groups   groups.Catalogue
	storage  activeStorage
}

func (a *articleAdmission) state() intakeState {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	return a.stateLocked()
}

func (a *articleAdmission) stateLocked() intakeState {
	return intakeState{
		settings: a.server.cfg.Articles, groups: a.server.groups, storage: a.server.storage.active,
	}
}

func (a *articleAdmission) file(ctx context.Context, source, id string, raw []byte) (counters.TransferDisposition, error) {
	disposition, err := a.fileArticle(ctx, source, id, raw)
	a.server.inbound.Record(disposition, len(raw))
	return disposition, err
}

func (a *articleAdmission) fileArticle(ctx context.Context, source, id string, raw []byte) (counters.TransferDisposition, error) {
	parsed, err := article.Parse(raw)
	if err != nil {
		return counters.TransferRejected, err
	}
	if parsed.MessageID != id {
		return counters.TransferRejected, errors.New("article Message-ID differs from offer")
	}
	active := a.state()
	arrived := a.now()
	if err := validateArticle(active.settings, len(raw), parsed.PostedAt, arrived); err != nil {
		return counters.TransferRejected, err
	}

	var filed []string
	for _, group := range parsed.Newsgroups {
		if _, carried := active.groups.Lookup(group); carried {
			filed = append(filed, group)
		}
	}
	if len(filed) == 0 {
		return counters.TransferRejected, errors.New("article has no carried newsgroup")
	}
	destination, found := groups.SelectStorageDestination(active.storage.rules, parsed.Newsgroups)
	if !found {
		return counters.TransferDeferred, errors.New("article storage has no matching rule")
	}

	incoming := admittedArticle{source: source, parsed: parsed, raw: raw, arrived: arrived, filed: filed, destination: destination}
	committed, err := a.commitArticle(ctx, active, incoming)
	a.finishArticle(ctx, incoming, committed)
	return committed.result, err
}

func validateArticle(cfg site.ArticleSettings, size int, posted, arrived time.Time) error {
	if size > cfg.MaxBytes {
		return nntpwire.ErrArticleTooLarge
	}
	if posted.Before(arrived.Add(-cfg.HistoryWindow)) {
		return errors.New("article is older than the posting cutoff")
	}
	return nil
}

type admittedArticle struct {
	source      string
	parsed      article.Parsed
	raw         []byte
	arrived     time.Time
	filed       []string
	destination string
	ownership   *metadata.PostOwnership
	withdrawal  *readerWithdrawal
}

type articleCommit struct {
	result   counters.TransferDisposition
	retained bool
}

// commitArticle writes the spool body and metadata. The buffer gate is
// released before finishArticle takes the control mutex to publish delivery.
func (a *articleAdmission) commitArticle(ctx context.Context, active intakeState, incoming admittedArticle) (articleCommit, error) {
	parsed := incoming.parsed
	id := parsed.MessageID
	entry := metadata.Article{History: metadata.History{MessageID: id, ArrivedAt: incoming.arrived, PostedAt: parsed.PostedAt}}
	if incoming.destination != "trash" {
		var protected spool.Token
		if incoming.withdrawal != nil && parsed.Headers.Get("Supersedes") != "" {
			var err error
			protected, err = a.history.Token(ctx, incoming.withdrawal.target)
			if err != nil && !errors.Is(err, spool.ErrUnavailable) {
				return articleCommit{result: counters.TransferDeferred}, err
			}
		}
		token, release, err := a.rotation.store(ctx, active.storage, incoming.destination, incoming.raw, protected)
		for errors.Is(err, errStaleStorage) || errors.Is(err, errMemberRetired) {
			// A sync made a member current after this filing took its
			// snapshot, or the member it chose was retired before it could
			// append. Either change is published by now, so file into the
			// published configuration instead.
			active.storage = a.state().storage
			token, release, err = a.rotation.store(ctx, active.storage, incoming.destination, incoming.raw, protected)
		}
		if errors.Is(err, spool.ErrRecordDoesNotFit) {
			return articleCommit{result: counters.TransferRejected}, err
		}
		if err != nil {
			return articleCommit{result: counters.TransferDeferred}, err
		}
		defer release()
		headers := parsed.Headers
		entry.Body = &metadata.BodyMetadata{
			Token: token, Newsgroups: parsed.Newsgroups, FiledGroups: incoming.filed,
			Headers: metadata.Headers{
				From:       headers.Get("From"),
				Date:       headers.Get("Date"),
				Subject:    headers.Get("Subject"),
				Newsgroups: headers.Get("Newsgroups"),
			},
		}
	}

	result, err := filingResult(a.history.Record(ctx, entry, parsed.Headers.Get("Expires"), func(filing *metadata.Filing) error {
		if request := incoming.withdrawal; request != nil {
			// A target ID can be reused once its ownership expires. Recheck
			// the key under the write lock before publishing the withdrawal.
			key, owned, err := filing.OwnedPostKey(request.target, incoming.ownership.AccountID, a.now())
			if err != nil {
				return err
			}
			if !owned || key != request.key {
				return errReaderWithdrawalNotOwned
			}
		}
		if incoming.ownership != nil {
			if err := filing.RecordOwner(entry.History, *incoming.ownership); err != nil {
				return err
			}
		}
		return applyWithdrawal(filing, active.storage, parsed)
	}))
	return articleCommit{result: result, retained: entry.Body != nil}, err
}

func (a *articleAdmission) finishArticle(ctx context.Context, incoming admittedArticle, committed articleCommit) {
	if committed.result != counters.TransferAccepted {
		return
	}
	if committed.retained {
		// A withdrawal can commit at any time after this article, before or
		// after it is queued. Delivery rechecks availability before each
		// offer and each body, so a withdrawn article is dropped there.
		a.server.enqueueRetained(ctx, incoming.source, incoming.parsed, incoming.arrived)
	}
	a.server.rememberGroupControl(incoming.parsed)
}

func filingResult(err error) (counters.TransferDisposition, error) {
	if errors.Is(err, metadata.ErrKnown) || errors.Is(err, errReaderWithdrawalNotOwned) {
		return counters.TransferRejected, err
	}
	if err != nil {
		return counters.TransferDeferred, err
	}
	return counters.TransferAccepted, nil
}
