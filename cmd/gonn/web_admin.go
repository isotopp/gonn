package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/adminapi"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/submission"
)

// webSite is what the web admin interface shows on each page.
type webSite struct {
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	UptimeSeconds int64             `json:"uptime_seconds"`
	Listeners     listenerAddresses `json:"listeners"`
}

func (s *daemon) webSite() any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return webSite{
		Name: s.cfg.PathIdentity, Version: releaseName(),
		UptimeSeconds: int64(time.Since(s.started) / time.Second), Listeners: s.listenerAddresses(),
	}
}

// webConnected counts who is connected, for the warnings before a change that cuts
// people off.
func (s *daemon) webConnected() adminapi.Connected {
	s.mu.Lock()
	registry := s.peers
	s.mu.Unlock()
	var now adminapi.Connected
	now.InboundPeers, now.Readers = s.nntp.Connected()
	for _, peer := range registry.Entries() {
		if s.outbound.OpenConnections(peer.Name) > 0 {
			now.OutboundPeers++
		}
	}
	now.WebReaders = s.management.WebReaders()
	return now
}

// respondToWeb runs req for an account of the web admin interface, as respond
// does for a command. The caller has checked that the account may do it. A
// *control.Refusal has the words for the browser. The text of any other error is
// for the log only.
func (s *daemon) respondToWeb(ctx context.Context, account string, req control.Request) (control.Response, error) {
	resp, err := s.carryOut(ctx, account, req)
	resp.Output, resp.Data = s.withoutPaths(resp.Output), s.errorsWithoutPaths(resp.Data)
	return resp, s.forWeb(req.Action, err)
}

// forWeb returns err with which an action failed as a *control.Refusal if the browser may
// have words for it, and else as it is.
func (s *daemon) forWeb(action string, err error) error {
	words := ""
	if err != nil {
		words = wordsForWeb(action, err)
	}
	if words == "" {
		return err
	}
	refusal := &control.Refusal{Words: s.withoutPaths(words), Cause: err}
	if first, found := errors.AsType[*control.Refusal](err); found {
		refusal.Line = first.Line
	}
	return refusal
}

// wordsForWeb returns what the browser may show of the error with which an action
// failed, or nothing for a fault that only the log explains.
func wordsForWeb(action string, err error) string {
	if words, ok := refusalOf(err); ok {
		return words
	}
	if check, found := errors.AsType[*checkFailure](err); found {
		return check.words
	}
	if fault, found := errors.AsType[*storage.Fault](err); found && !errors.Is(err, context.Canceled) {
		if why := diskFault(err); why != "" {
			return fmt.Sprintf("%s (%s)", fault.Words, why)
		}
		return fault.Words
	}
	words := ""
	switch action {
	case "config.set", "reload":
		words, _ = siteFault(err)
	case "mail.check":
		words, _ = mailFault(err)
	default:
		words = storageFault(action, err)
	}
	return words
}

// storageEnds say what became of the storage when the disk or the system failed an
// action. A failure after which something else is true is a storage.Fault.
var storageEnds = map[string]string{
	"storage.sync":              "gonn could not apply the staged changes%s; the storage is as before, and they are still staged",
	"storage.discard":           "gonn could not drop the staged changes%s",
	"storage.buffer.add":        "gonn could not stage the change%s; nothing was changed",
	"storage.metabuf.add":       "gonn could not stage the change%s; nothing was changed",
	"storage.metabuf.remove":    "gonn could not stage the change%s; nothing was changed",
	"storage.rule.set":          "gonn could not stage the change%s; nothing was changed",
	"storage.rule.remove":       "gonn could not stage the change%s; nothing was changed",
	"storage.buffer.retire":     "gonn could not retire the buffer%s; nothing was changed",
	"storage.buffer.drain":      "gonn could not read the buffer to its end%s; no article was removed",
	"storage.buffer.remove":     "gonn could not delete the buffer%s; it is still there",
	"storage.buffer.autoremove": "gonn could not delete the buffer or mark it for that%s; it is still there",
	"storage.rule.list":         "gonn cannot read what is staged%s",
	"storage.sync.plan":         "gonn cannot say what is staged and how much space is free%s",
}

// diskFault says why the disk or the system refuses to read or write, or nothing if err is
// something else.
func diskFault(err error) string {
	for _, known := range []struct {
		err   error
		words string
	}{
		{syscall.ENOSPC, "the disk is full"}, {fs.ErrPermission, "the system does not let it use a file in the site or storage directory"},
		{syscall.EROFS, "the disk is read-only"}, {syscall.EIO, "the disk failed to read or write"},
	} {
		if errors.Is(err, known.err) {
			return known.words
		}
	}
	return ""
}

// storageFault returns the words for a fault of the disk or the system with which an
// action for the storage fails, or nothing. They have no path and no text of the system.
// The journal has those, but not of an action that only reads: a fault without a name
// here then stays one, for the log.
func storageFault(action string, err error) string {
	end, found := storageEnds[action]
	if !found || errors.Is(err, context.Canceled) {
		return ""
	}
	why := diskFault(err)
	if why != "" {
		why = ": " + why
	}
	if known, _ := control.ActionOf(action); why == "" && known.Effect == control.Reads {
		return ""
	} else if why == "" {
		why = " (the journal has the reason)"
	}
	return fmt.Sprintf(end, why)
}

// refuseToWeb returns why an account of the web admin interface may not do what a
// command may, or nil. It goes by who asks and not by the call, so that it holds for
// every way from the web to an action (ADR 0003 of the epic web-admin).
func refuseToWeb(by string, req control.Request) error {
	if req.Action == "spam.drop" {
		_, req = control.Carried(req.Args)
	}
	if by == control.ByCommand || req.Action != "config.set" || len(req.Args) == 0 {
		return nil
	}
	if why := site.WebRefusal(req.Args[0]); why != "" {
		return fmt.Errorf("the web may not change %s: %s", req.Args[0], why)
	}
	return nil
}

// siteFault returns the words for a fault with which a change of the settings or a
// reload fails and that the operator can mend: an address that gonn cannot listen on,
// or a file that is missing or closed to it. ok is false for any other.
func siteFault(err error) (words string, ok bool) {
	if listen, found := errors.AsType[*net.OpError](err); found && listen.Op == "listen" {
		address := "that address"
		if listen.Addr != nil {
			address = listen.Addr.String()
		}
		unknown, noName := errors.AsType[*net.DNSError](err)
		switch {
		case noName:
			return fmt.Sprintf("gonn cannot listen there: the name %s has no address", unknown.Name), true
		case errors.Is(err, syscall.EADDRINUSE):
			return fmt.Sprintf("gonn cannot listen on %s: something else does already", address), true
		case errors.Is(err, syscall.EADDRNOTAVAIL):
			return fmt.Sprintf("gonn cannot listen on %s: this computer does not have that address", address), true
		case errors.Is(err, fs.ErrPermission):
			return fmt.Sprintf("gonn cannot listen on %s: the system does not allow it, as for most ports below 1024", address), true
		}
		return "", false
	}
	if file, found := errors.AsType[*site.SecretFileError](err); found {
		return file.Error(), true
	}
	if file, found := errors.AsType[*fs.PathError](err); found {
		// Its name is enough for the operator, who knows where the files are.
		name := newFile.ReplaceAllString(filepath.Base(file.Path), "$1")
		switch {
		case errors.Is(file, fs.ErrNotExist):
			return fmt.Sprintf("the file %s is not there", name), true
		case errors.Is(file, fs.ErrPermission):
			return fmt.Sprintf("the system does not let gonn use the file %s", name), true
		}
	}
	return "", false
}

// mailFault returns the words for a mail check that failed: the step, and what the mail
// server or the network said. They are for the operator, and submission keeps the
// password out of them. ok is false if gonn itself ended the check.
func mailFault(err error) (words string, ok bool) {
	failed, found := errors.AsType[*submission.Error](err)
	if !found || errors.Is(err, context.Canceled) {
		return "", false
	}
	return failed.Error(), true
}

// refuseText is the refusal of a text that somebody sent, with the line that is wrong.
func refuseText(err error) error {
	refusal := &control.Refusal{Words: err.Error()}
	if wrong, ok := errors.AsType[*sitefile.LineError](err); ok {
		refusal.Line = wrong.Line
	}
	return refusal
}

// refusalOf returns the words of an error with which gonn refuses a request, for
// somebody who must not see errors of the disk or the system. ok is false if the
// error is such a fault, or has one in it.
//
// Most refusals are made with errors.New and fmt.Errorf, all over gonn, and the
// errors of the system, of SQLite, of Pebble and of the network have types of their
// own. So an error is a refusal if all in it are of the types below, and none is a
// known fault. One of a new type is a fault until it is entered here, so that
// nothing gets out by accident. A useful refusal with a fault as its cause is made as
// a control.Refusal.
func refusalOf(err error) (words string, ok bool) {
	words = err.Error()
	var check func(error) bool
	check = func(err error) bool {
		if refusal, ok := err.(*control.Refusal); ok {
			words = strings.Replace(words, refusal.Error(), refusal.Words, 1)
			return true
		}
		for _, fault := range plainFaults {
			if err == fault {
				return false
			}
		}
		if !refusalTypes[reflect.TypeOf(err)] {
			return false
		}
		switch err := err.(type) {
		case interface{ Unwrap() error }:
			inner := err.Unwrap()
			return inner == nil || check(inner)
		case interface{ Unwrap() []error }:
			for _, inner := range err.Unwrap() {
				if !check(inner) {
					return false
				}
			}
		}
		return true
	}
	if !check(err) {
		return "", false
	}
	return words, true
}

// refuseFor returns an error with the words and the cause. If the cause is a fault,
// the browser still gets the words, for a change that was done in part.
func refuseFor(words string, cause error) error {
	if _, ok := refusalOf(cause); ok {
		return fmt.Errorf("%s: %w", words, cause)
	}
	return &control.Refusal{Words: words, Cause: cause}
}

var refusalTypes = func() map[reflect.Type]bool {
	inner := errors.New("inner")
	types := map[reflect.Type]bool{}
	for _, err := range []error{
		inner, fmt.Errorf("plain"), fmt.Errorf("%w", inner), fmt.Errorf("%w, %w", inner, inner), errors.Join(inner),
		// What is wrong with an argument or a file that the operator wrote.
		new(strconv.NumError), strconv.ErrSyntax, new(net.AddrError), new(time.ParseError), new(yaml.TypeError),
		new(peers.LegacySourceError), new(sitefile.LineError),
	} {
		types[reflect.TypeOf(err)] = true
	}
	return types
}()

// plainFaults are the errors made with errors.New that are none of gonn's
// refusals.
var plainFaults = []error{
	fs.ErrInvalid, fs.ErrPermission, fs.ErrExist, fs.ErrNotExist, fs.ErrClosed,
	io.EOF, io.ErrUnexpectedEOF, io.ErrShortWrite, io.ErrShortBuffer, io.ErrNoProgress, io.ErrClosedPipe,
	context.Canceled, sql.ErrNoRows, sql.ErrConnDone, sql.ErrTxDone,
	articles.ErrClosed, articles.ErrDamaged, metadata.ErrDamaged,
}
