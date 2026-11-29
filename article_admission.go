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
	known, err := a.history.Known(ctx, id)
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
	if len(raw) > active.settings.MaxBytes {
		return transferRejected, errArticleTooLarge
	}
	arrived := a.now()
	if parsed.PostedAt.Before(arrived.Add(-active.settings.HistoryWindow)) {
		return transferRejected, errors.New("article is older than the posting cutoff")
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

	entry := metadata.Article{History: metadata.History{MessageID: id, ArrivedAt: arrived, PostedAt: parsed.PostedAt}}
	var release func()
	if destination != "trash" {
		buffer := active.storage.buffers[destination]
		if buffer == nil {
			return transferDeferred, errors.New("article storage destination is unavailable")
		}
		var writable bool
		release, writable = buffer.beginWrite()
		if !writable {
			return transferDeferred, errors.New("article storage destination was retired")
		}
		defer release()
		token, err := buffer.Store(raw)
		if errors.Is(err, spool.ErrRecordDoesNotFit) {
			return transferRejected, err
		}
		if err != nil {
			return transferDeferred, err
		}
		headers := parsed.Headers
		locks, locked := cancelLocks(headers)
		entry.Body = &metadata.BodyMetadata{
			Token: token, Newsgroups: parsed.Newsgroups, FiledGroups: filed,
			CancelLock: &locks, CancelLockPresent: locked,
			Headers: metadata.Headers{
				From:       headers.Get("From"),
				Date:       headers.Get("Date"),
				Subject:    headers.Get("Subject"),
				Newsgroups: headers.Get("Newsgroups"),
			},
		}
	}

	var withdrewCurrent, addedPending bool
	result, err := filingResult(a.history.Record(ctx, entry, parsed.Headers.Get("Expires"), func(filing *metadata.Filing) error {
		var err error
		withdrewCurrent, err = applyPendingCancels(filing, parsed, arrived)
		if err != nil || withdrewCurrent {
			return err
		}
		addedPending, withdrewCurrent, err = applyCancel(filing, active, parsed, arrived)
		return err
	}))
	if release != nil {
		release() // Release before publishing delivery or group-control work.
	}
	if result == transferAccepted {
		if addedPending {
			select {
			case a.withdrawalChanged <- struct{}{}:
			default:
			}
		}
		if !withdrewCurrent {
			if entry.Body != nil {
				// Recheck in case another accepted article has just withdrawn this one.
				if _, err := a.history.Token(ctx, id); err == nil {
					a.server.enqueueRetained(ctx, source, parsed, arrived)
				}
			}
			a.server.rememberGroupControl(parsed)
		}
	}
	return result, err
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
