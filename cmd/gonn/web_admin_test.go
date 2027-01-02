package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/storage"
)

// The words of a refusal reach the browser, and nothing of a fault does, however
// deep it is.
func TestRefusalsAndFaults(t *testing.T) {
	t.Parallel()
	_, noFile := os.Open(filepath.Join(t.TempDir(), "secret-path"))
	_, badPattern := groups.Compile("a..b")
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, badSQL := db.ExecContext(t.Context(), "nonsense")
	if noFile == nil || badPattern == nil || badSQL == nil {
		t.Fatal("no error to test with")
	}
	refused := errors.New("group \"a\" is not carried")
	full := &control.Refusal{Words: "nothing was changed", Cause: syscall.ENOSPC}
	for _, c := range []struct {
		err   error
		words string // Empty for a fault.
	}{
		{refused, refused.Error()},
		{badPattern, badPattern.Error()},
		{fmt.Errorf("peer %q: %w", "a", refused), `peer "a": ` + refused.Error()},
		{errors.Join(refused, badPattern), refused.Error() + "\n" + badPattern.Error()},
		{full, "nothing was changed"},
		{fmt.Errorf("%w; try again", full), "nothing was changed; try again"},
		{&control.Refusal{Words: "no"}, "no"},
		{errors.Join(full, noFile), ""},
		{noFile, ""},
		{fmt.Errorf("save: %w", noFile), ""},
		{errors.Join(refused, noFile), ""},
		{fmt.Errorf("%w: %w", refused, noFile), ""},
		{syscall.EIO, ""},
		{badSQL, ""},
		{fmt.Errorf("save: %w", io.ErrUnexpectedEOF), ""},
		{fmt.Errorf("save: %w", fs.ErrNotExist), ""},
		{&net.OpError{Op: "listen", Err: syscall.EADDRINUSE}, ""},
		{context.Canceled, ""},
		{context.DeadlineExceeded, ""},
		{fmt.Errorf("%w: page 3", metadata.ErrDamaged), ""},
		{articles.ErrDamaged, ""},
	} {
		words, ok := refusalOf(c.err)
		if ok != (c.words != "") || words != c.words {
			t.Errorf("%v: %q, %v; want %q", c.err, words, ok, c.words)
		}
	}
}

// A change that was done in part says so, whatever went wrong. The command also shows
// the cause.
func TestAFaultAfterAChangeHasWords(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		cause error
		words string
	}{
		{syscall.EIO, "removed peer"},
		{errors.New("it exists; try again"), "removed peer: it exists; try again"},
	} {
		err := refuseFor("removed peer", c.cause)
		if words, ok := refusalOf(err); !ok || words != c.words || err.Error() != "removed peer: "+c.cause.Error() {
			t.Errorf("%v: %q, %v; want %q", err, words, ok, c.words)
		}
	}
}

// Real actions of the daemon: a refusal has the command's words, and a file that
// cannot be written is a fault. Both are in the journal under the account.
func TestRespondToWeb(t *testing.T) {
	captureLog(t)
	var entered []metadata.JournalEntry
	s := &daemon{site: filepath.Join(t.TempDir(), "missing"), journal: journalFunc(func(_ context.Context, entry metadata.JournalEntry) error {
		entered = append(entered, entry)
		return nil
	})}
	registry, err := peers.NewRegistry(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.peers = registry
	s.admins.Publish(admins.Accounts{"zoe": {Name: "zoe", Access: admins.Full}})

	_, err = s.respondToWeb(t.Context(), "kris", control.Request{Action: "peer.inbound.remove", Args: []string{"nobody"}})
	refusal, ok := err.(*control.Refusal)
	if !ok || refusal.Words != `unknown peer "nobody"` {
		t.Errorf("an unknown peer: %#v", err)
	}
	// The directory of the site is not there.
	_, err = s.respondToWeb(t.Context(), "kris", control.Request{Action: "admin.disable", Args: []string{"zoe"}})
	if _, ok := err.(*control.Refusal); err == nil || ok {
		t.Errorf("a file that cannot be written: %#v", err)
	}
	if len(entered) != 2 || entered[0].By != "kris" || entered[1].By != "kris" || !strings.Contains(entered[1].Error, "missing") {
		t.Errorf("entered %+v", entered)
	}
	if resp, err := s.respondToWeb(t.Context(), "kris", control.Request{Action: "admin.list"}); err != nil || !strings.Contains(string(resp.Data), "zoe") {
		t.Errorf("a list: %s, %v", resp.Data, err)
	}
}

// The daemon itself refuses to send a stored password elsewhere, whatever call of the web
// asks for it. The password is in no error and not in the journal.
func TestTheWebCannotSendAStoredPasswordElsewhere(t *testing.T) {
	captureLog(t)
	var entered []metadata.JournalEntry
	s := &daemon{journal: journalFunc(func(_ context.Context, entry metadata.JournalEntry) error {
		entered = append(entered, entry)
		return nil
	})}
	var err error
	if s.peers, err = peers.NewRegistry([]peers.Peer{{Name: "down", Outbound: &peers.Outbound{Address: "news.example.net:563", Username: "out", Password: "fixture-stored"}}}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"down", "evil.example.net:563", "out", ""},
		{"down", "", "", "", "tls-mode", "starttls"},
		{"down", "", "", "", "tls-name", "evil.example.net"},
		{"down", "", "", "", "tls-ca", "/tmp/evil.pem"},
	} {
		_, err := s.respondToWeb(t.Context(), "kris", control.Request{Action: "peer.outbound.set", Args: args})
		if refusal, ok := err.(*control.Refusal); !ok || strings.Contains(refusal.Error(), "fixture-stored") {
			t.Errorf("%q: %v", args, err)
		}
		if peer, _ := s.peers.Lookup("down"); peer.Outbound.Address != "news.example.net:563" || peer.Outbound.TLSMode+peer.Outbound.TLSName+peer.Outbound.TLSCA != "" {
			t.Errorf("%q changed the peer to %+v", args, peer.Outbound)
		}
	}
	if len(entered) != 4 || strings.Contains(fmt.Sprintf("%+v", entered), "fixture-stored") {
		t.Errorf("entered %+v", entered)
	}
}

// A fault of the disk or the system during an action for the storage has words that say
// what became of the storage, and no path. One without a name says where the reason is, or
// is for the log if no journal has it.
func TestFaultsOfTheStorage(t *testing.T) {
	t.Parallel()
	const path = "/srv/news/storage/local.cycbuff"
	full := fmt.Errorf("preallocate buffer file %q: %w", path, &fs.PathError{Op: "write", Path: path, Err: syscall.ENOSPC})
	for _, c := range []struct {
		action string
		err    error
		want   string // Empty for a fault without words.
	}{
		{"storage.sync", errors.Join(full, nil), "gonn could not apply the staged changes: the disk is full; the storage is as before, and they are still staged"},
		{"storage.sync", errors.New("storage rules require a final catch-all"), "storage rules require a final catch-all"},
		{"storage.sync", syscall.ENXIO, "gonn could not apply the staged changes (the journal has the reason); the storage is as before, and they are still staged"},
		{"storage.sync", &storage.Fault{Words: "a file is in the way", Err: full}, "a file is in the way (the disk is full)"},
		{"storage.sync", &storage.Fault{Words: "a file is in the way", Err: errors.New(path)}, "a file is in the way"},
		{"storage.sync", fmt.Errorf("allocate: %w", context.Canceled), ""},
		{"storage.buffer.drain", &storage.Fault{Words: "drain it again", Err: context.Canceled}, ""},
		{"storage.rule.set", &fs.PathError{Op: "open", Path: path, Err: syscall.EACCES}, "gonn could not stage the change: the system does not let it use a file in the site or storage directory; nothing was changed"},
		{"storage.rule.list", &fs.PathError{Op: "read", Path: path, Err: syscall.EIO}, "gonn cannot read what is staged: the disk failed to read or write"},
		{"storage.rule.list", syscall.ENXIO, ""},
		{"storage.buffer.remove", syscall.EIO, "gonn could not delete the buffer: the disk failed to read or write; it is still there"},
		{"storage.buffer.autoremove", syscall.EIO, "gonn could not delete the buffer or mark it for that: the disk failed to read or write; it is still there"},
		{"stats", syscall.EIO, ""},
	} {
		if got := wordsForWeb(c.action, c.err); got != c.want {
			t.Errorf("%s: %v:\ngot  %q\nwant %q", c.action, c.err, got, c.want)
		}
	}
	for _, action := range control.ActionNames() {
		if strings.HasPrefix(action, "storage.") && storageEnds[action] == "" && !slices.Contains([]string{"storage.check", "storage.buffer.list", "storage.buffer.cleanup"}, action) {
			t.Errorf("%s has no words for a full disk", action)
		}
	}
}
