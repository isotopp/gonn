package main

import (
	"context"
	"log/slog"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/metadata"
)

// accountsOf returns those of names that are accounts of a service, as the log names it.
func (s *daemon) accountsOf(service string, names []string) (accounts []string) {
	s.mu.Lock()
	readers, registry := s.readers, s.peers
	s.mu.Unlock()
	is := func(string) bool { return false }
	switch service {
	case metadata.ReaderService, metadata.WebReaderService:
		is = func(name string) bool { _, found := readers[name]; return found }
	case "admin":
		admins := s.admins.Accounts()
		is = func(name string) bool { _, found := admins[name]; return found }
	case metadata.TransitService:
		is = registry.HasInbound
	case "management":
		is = func(name string) bool { _, found := registry.ManagementCredential(name); return found }
	}
	for _, name := range names {
		if is(name) {
			accounts = append(accounts, name)
		}
	}
	return accounts
}

// endedSessions looks how many sessions on the web a request will end, if it is one that
// ends those of an account. It returns what enters that once the request was carried out, or
// nil. The number is that of the moment before, and it is no error if it cannot be read.
func (s *daemon) endedSessions(ctx context.Context, by string, req control.Request) (enter func()) {
	if len(req.Args) == 0 || s.ownEntries == nil {
		return nil
	}
	name, service, count := req.Args[0], "", 0
	switch req.Action {
	case "admin.rotate", "admin.disable", "admin.remove":
		service, count = "admin", s.management.AdminSessions(name)
	case "user.rotate", "user.disable":
		service, count = metadata.WebReaderService, s.readerSessions(ctx, name)
	}
	if count == 0 {
		return nil
	}
	return func() { s.ownEntries.SessionsEnded(by, control.User(ctx), name, service, count) }
}

func (s *daemon) readerSessions(ctx context.Context, name string) int {
	s.mu.Lock()
	account, found := s.readers[name]
	s.mu.Unlock()
	if !found || account.Disabled {
		return 0
	}
	db, err := s.users.BorrowExisting(ctx, account.AccountID)
	if err != nil {
		return 0 // Usually there is none, since the reader was never on the web.
	}
	defer db.Return()
	count, err := db.CountSessions(ctx, account.PasswordMark())
	if err != nil {
		return 0
	}
	return count
}

// forgetRemovedReader deletes the logins of a reader whose account is gone.
func (s *daemon) forgetRemovedReader(name string) {
	s.mu.Lock()
	_, found := s.readers[name]
	s.mu.Unlock()
	if !found {
		s.ownEntries.ForgetReader(name)
	}
}

// forgetUnknownReaders does the same at the start for all whose account is gone: that can
// have happened while the daemon was stopped, or just before it crashed.
func (s *daemon) forgetUnknownReaders(ctx context.Context) {
	if !s.accountsFileExists() {
		return
	}
	names, err := s.controls.ReaderLoginNames(ctx)
	if err != nil {
		slog.Warn("look in the journal for logins of removed readers", "error", err)
		return
	}
	for _, name := range names {
		s.forgetRemovedReader(name)
	}
}
