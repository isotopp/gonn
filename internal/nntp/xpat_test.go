package nntp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gonn/internal/articles"
	"gonn/internal/reader"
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
	lines, err := s.readBatch(t.Context(), reader.Group{}, make([]articles.GroupArticle, 100), fieldSearch{})
	if err == nil || !strings.Contains(err.Error(), "panic: ") {
		t.Errorf("%d lines, %v", len(lines), err)
	}
	if left := len(s.searchReading); left != 0 {
		t.Errorf("%d places are taken", left)
	}
}
