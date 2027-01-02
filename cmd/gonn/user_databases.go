package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/reader"
)

// usersDir is the directory of the web readers' databases, in the
// storage directory.
const usersDir = "users"

// removeUnknownUserDatabases deletes the databases of accounts that are not
// in s.readers: the daemon may have been stopped when they went. It runs at
// the start, before anything opens a database. A failure only leaves files
// behind for the next start.
func (s *daemon) removeUnknownUserDatabases() {
	if !s.accountsFileExists() {
		return
	}
	accounts := make([]string, 0, len(s.readers))
	for _, account := range s.readers {
		accounts = append(accounts, account.AccountID)
	}
	if err := s.users.RemoveExcept(accounts); err != nil {
		slog.Warn("remove the user databases of missing accounts", "error", err)
	}
}

// removeDroppedUserDatabases requires the daemon's mutex. After a reload it
// deletes the databases of the accounts in before that are no longer in
// s.readers. A failure only leaves files behind for the next start.
func (s *daemon) removeDroppedUserDatabases(before reader.Accounts) {
	if !s.accountsFileExists() {
		return
	}
	kept := make(map[string]bool, len(s.readers))
	for _, account := range s.readers {
		kept[account.AccountID] = true
	}
	for _, account := range before {
		if kept[account.AccountID] {
			continue
		}
		if _, found := s.readers[account.Username]; !found {
			s.ownEntries.ForgetReader(account.Username)
		}
		if err := s.users.Remove(account.AccountID); err != nil {
			slog.Warn("remove the user database of a missing account", "account", account.AccountID, "error", err)
		}
	}
}

// accountsFileExists reports whether s.readers come from a file. A missing
// readers.yaml means a site without accounts, but also a wrong paths.nnrp or
// a lost file, so it is no reason to delete what readers stored.
func (s *daemon) accountsFileExists() bool {
	_, err := os.Lstat(filepath.Join(s.nnrpDir(), reader.AccountsFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("check the reader accounts file", "error", err)
	}
	return err == nil
}

// changeReaders requires the daemon's mutex. It runs a reader account
// command, and deletes the database of an account it removes.
func (s *daemon) changeReaders(action string, args []string) (string, error) {
	before := s.readers
	next, err := before.Change(s.nnrpDir(), action, args)
	if err != nil {
		return "", err
	}
	s.readers = next
	if action == "user.remove" {
		// A web login under way sees first that the account is gone, so it
		// does not make the database again.
		s.readerCore.Publish(s.readerSettings())
		if err := s.users.Remove(before[args[0]].AccountID); err != nil {
			return "", &control.Refusal{Words: fmt.Sprintf("removed reader %q, but not its database, which the next start tries again", args[0]), Cause: err}
		}
	}
	return "", nil
}
