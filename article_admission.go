package main

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"gonn/internal/article"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/spool"
)

const metadataFilename = "metadata.sqlite"

type transferDisposition uint8

const (
	transferWanted transferDisposition = iota
	transferRefused
	transferDeferred
	transferRejected
	transferAccepted
)

type articleAdmission struct {
	server  *controlServer
	history *metadata.Store
	mu      sync.Mutex
	pending map[string]struct{}

	now               func() time.Time
	withdrawalChanged chan struct{}
	promotionMu       sync.Mutex
}

func openArticleAdmission(ctx context.Context, server *controlServer) (*articleAdmission, error) {
	dir := sitePath(server.site, server.cfg.Paths.Storage)
	history, err := metadata.Open(ctx, filepath.Join(dir, metadataFilename))
	if err != nil {
		return nil, err
	}
	return &articleAdmission{
		server: server, history: history, pending: make(map[string]struct{}),
		now: time.Now, withdrawalChanged: make(chan struct{}, 1),
	}, nil
}

func (a *articleAdmission) close() error {
	return a.history.Close()
}

// offer checks history and prevents simultaneous transfers from filing the
// same ID. The caller owns the reservation until it has finished the transfer.
func (a *articleAdmission) offer(ctx context.Context, id string, reserve bool) (transferDisposition, func()) {
	a.mu.Lock()
	_, pending := a.pending[id]
	if reserve && !pending {
		a.pending[id] = struct{}{}
	}
	a.mu.Unlock()
	if pending {
		return transferDeferred, nil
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
			return transferDeferred, nil
		}
		return transferRefused, nil
	}
	return transferWanted, release
}

type intakeState struct {
	settings   articleSettings
	groups     groups.Catalogue
	storage    activeStorage
	withdrawal withdrawalSettings
}

func (a *articleAdmission) state() intakeState {
	a.server.mu.Lock()
	defer a.server.mu.Unlock()
	return a.stateLocked()
}

func (a *articleAdmission) stateLocked() intakeState {
	return intakeState{
		settings: a.server.cfg.Articles, groups: a.server.groups, storage: a.server.storage.active,
		withdrawal: a.server.cfg.Withdrawal,
	}
}

func (a *articleAdmission) file(ctx context.Context, source, id string, raw []byte) (transferDisposition, error) {
	parsed, err := article.Parse(raw)
	if err != nil {
		return transferRejected, err
	}
	if parsed.MessageID != id {
		return transferRejected, errors.New("article Message-ID differs from offer")
	}
	active := a.state()
	arrived := a.now()
	if err := active.settings.validateArticle(len(raw), parsed.PostedAt, arrived); err != nil {
		return transferRejected, err
	}

	var filed []string
	for _, group := range parsed.Newsgroups {
		if _, carried := active.groups.Lookup(group); carried {
			filed = append(filed, group)
		}
	}
	if len(filed) == 0 {
		return transferRejected, errors.New("article has no carried newsgroup")
	}
	destination, found := groups.SelectStorageDestination(active.storage.rules, parsed.Newsgroups)
	if !found {
		return transferDeferred, errors.New("article storage has no matching rule")
	}

	incoming := admittedArticle{source: source, parsed: parsed, raw: raw, arrived: arrived, filed: filed, destination: destination}
	if len(parsed.Headers.Values("Supersedes")) != 0 {
		return a.acceptSupersede(ctx, active, incoming)
	}
	result, readied, err := a.publishArticle(ctx, active, incoming, arrived, false)
	if err == nil && readied {
		a.releaseReplacements(ctx)
	}
	return result, err
}

func (cfg articleSettings) validateArticle(size int, posted, arrived time.Time) error {
	if size > cfg.MaxBytes {
		return errArticleTooLarge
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
}

type articleCommit struct {
	result          transferDisposition
	retained        bool
	withdrewCurrent bool
	addedPending    bool
	readied         bool
}

func (a *articleAdmission) publishArticle(ctx context.Context, active intakeState, incoming admittedArticle, resolveAt time.Time, promoting bool) (transferDisposition, bool, error) {
	committed, err := a.commitArticle(ctx, active, incoming, resolveAt, promoting)
	a.finishArticle(ctx, incoming, committed)
	return committed.result, committed.readied, err
}

// commitArticle writes the spool body and metadata. The buffer gate is
// released before finishArticle takes the control mutex to publish delivery.
func (a *articleAdmission) commitArticle(ctx context.Context, active intakeState, incoming admittedArticle, resolveAt time.Time, promoting bool) (articleCommit, error) {
	parsed := incoming.parsed
	id := parsed.MessageID
	entry := metadata.Article{History: metadata.History{MessageID: id, ArrivedAt: incoming.arrived, PostedAt: parsed.PostedAt}}
	if incoming.destination != "trash" {
		buffer := active.storage.buffers[incoming.destination]
		if buffer == nil {
			return articleCommit{result: transferDeferred}, errors.New("article storage destination is unavailable")
		}
		release, writable := buffer.beginWrite()
		if !writable {
			return articleCommit{result: transferDeferred}, errors.New("article storage destination was retired")
		}
		defer release()
		token, err := buffer.Store(incoming.raw)
		if errors.Is(err, spool.ErrRecordDoesNotFit) {
			return articleCommit{result: transferRejected}, err
		}
		if err != nil {
			return articleCommit{result: transferDeferred}, err
		}
		headers := parsed.Headers
		locks, locked := cancelLocks(headers)
		entry.Body = &metadata.BodyMetadata{
			Token: token, Newsgroups: parsed.Newsgroups, FiledGroups: incoming.filed,
			CancelLock: &locks, CancelLockPresent: locked,
			Headers: metadata.Headers{
				From:       headers.Get("From"),
				Date:       headers.Get("Date"),
				Subject:    headers.Get("Subject"),
				Newsgroups: headers.Get("Newsgroups"),
			},
		}
	}

	committed := articleCommit{retained: entry.Body != nil}
	result, err := filingResult(a.history.Record(ctx, entry, parsed.Headers.Get("Expires"), func(filing *metadata.Filing) error {
		var err error
		if promoting {
			if err := filing.ConsumeReplacement(id); err != nil {
				return err
			}
		}
		committed.withdrewCurrent, committed.readied, err = applyPendingWithdrawals(filing, parsed, resolveAt)
		if err != nil || committed.withdrewCurrent || promoting {
			return err
		}
		committed.addedPending, committed.withdrewCurrent, err = applyCancel(filing, active, parsed, incoming.arrived)
		return err
	}))
	committed.result = result
	return committed, err
}

func (a *articleAdmission) finishArticle(ctx context.Context, incoming admittedArticle, committed articleCommit) {
	if committed.result != transferAccepted {
		return
	}
	if committed.addedPending {
		a.notifyWithdrawalWork()
	}
	if committed.withdrewCurrent {
		return
	}
	if committed.retained {
		// Recheck in case another accepted article has just withdrawn this one.
		if _, err := a.history.Token(ctx, incoming.parsed.MessageID); err == nil {
			a.server.enqueueRetained(ctx, incoming.source, incoming.parsed, incoming.arrived)
		}
	}
	a.server.rememberGroupControl(incoming.parsed)
}

func filingResult(err error) (transferDisposition, error) {
	if errors.Is(err, metadata.ErrKnown) {
		return transferRejected, err
	}
	if err != nil {
		return transferDeferred, err
	}
	return transferAccepted, nil
}
