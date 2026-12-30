package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"reflect"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"gonn/internal/articles"
	"gonn/internal/control"
	"gonn/internal/metadata"
	"gonn/internal/peers"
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

// respondToWeb runs req for an account of the web admin interface, as respond
// does for a command. The caller has checked that the account may do it. A
// *control.Refusal has the words for the browser. The text of any other error is
// for the log only.
func (s *daemon) respondToWeb(ctx context.Context, account string, req control.Request) (control.Response, error) {
	resp, err := s.carryOut(ctx, account, req)
	if err == nil {
		return resp, nil
	}
	if words, ok := refusalOf(err); ok {
		return resp, &control.Refusal{Words: words, Cause: err}
	}
	return resp, err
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
		new(peers.LegacySourceError),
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
