package nntp

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/searchlimit"
)

// A match of a huge header ends with the command. Without that, this one
// takes many seconds.
func TestXPATMatchEndsWithItsContext(t *testing.T) {
	pattern := parseXPATPattern("*" + strings.Repeat("a", 500) + "b*")
	found := reader.Article{Raw: []byte("Subject: " + strings.Repeat("a", 8<<20) + "\r\n\r\nx\r\n")}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	began := time.Now()
	line, err := fieldSearch{"Subject", pattern}.line(ctx, "1", found)
	if line != "" || !errors.Is(err, context.DeadlineExceeded) || time.Since(began) > 2*time.Second {
		t.Errorf("%d bytes and %v after %v", len(line), err, time.Since(began))
	}
}

// Articles come from strangers. One that makes gonn panic ends the command and
// not the daemon, and leaves the places for reading free.
func TestXPATSurvivesAPanic(t *testing.T) {
	s := &Service{searchReading: make(chan struct{}, 2)}
	// A group without its view panics when it is read.
	lines, err := s.readBatch(t.Context(), reader.Group{}, make([]articles.GroupArticle, 100), searchPart, searchOutput, fieldSearch{})
	if err == nil || !strings.Contains(err.Error(), "panic: ") {
		t.Errorf("%d lines, %v", len(lines), err)
	}
	if left := len(s.searchReading); left != 0 {
		t.Errorf("%d places are taken", left)
	}
}

// A command that ends in the middle of its turn leaves the turn to others.
func TestALongRangeThatFailsGivesItsTurnBack(t *testing.T) {
	conn, client := net.Pipe()
	defer func() { _, _ = conn.Close(), client.Close() }()
	service := &Service{searchReading: make(chan struct{}, 1), searches: searchlimit.New()}
	s := &nntpSession{service: service, conn: conn, reader: bufio.NewReader(conn)}
	broken := errors.New("a broken disk")
	for range 3 {
		// The end of a command sets it, and the session clears it before the next.
		_ = conn.SetReadDeadline(time.Time{})
		err := s.inTurns(t.Context(), func(ctx context.Context, turns *turns) error {
			if err := turns.take(ctx); err != nil {
				return err
			}
			return broken
		})
		if !errors.Is(err, broken) {
			t.Fatal(err)
		}
	}
	if len(service.searchReading) != 0 || service.searches.Searches() != 0 {
		t.Errorf("%d places are taken by %d commands", len(service.searchReading), service.searches.Searches())
	}
}
