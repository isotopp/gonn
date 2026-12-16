package nntp_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"gonn/internal/admission"
	"gonn/internal/counters"
	"gonn/internal/metadata"
	"gonn/internal/nntp"
	"gonn/internal/spool"
)

// TestNewnewsLoad measures NEWNEWS over a long history, and what it does
// to filing and to another reader. It is opt-in:
//
//	GONN_LOAD_HISTORY=1000000 go test -count=1 -timeout 30m -run 'TestNewnewsLoad$' -v ./internal/nntp
//
// The rows arrived evenly over 30 days. One in ten has no article, and one
// in five is a crosspost.
func TestNewnewsLoad(t *testing.T) {
	rows, _ := strconv.Atoi(os.Getenv("GONN_LOAD_HISTORY"))
	if rows <= 0 {
		t.Skip("set GONN_LOAD_HISTORY to the number of rows to measure NEWNEWS")
	}
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	now := time.Now()
	const span = 30 * 24 * time.Hour
	began := time.Now()
	seedHistory(t, s, rows, now, span)
	t.Logf("filed %d rows in %v", rows, time.Since(began).Round(time.Second))
	if err := s.history.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}

	lister := s.reader()
	list := func(name, wildmat string, since time.Time) {
		began := time.Now()
		if err := lister.raw.SetDeadline(began.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		lister.write("NEWNEWS " + wildmat + " " + since.UTC().Format("20060102 150405") + " GMT\r\n")
		lister.expectLine(newnewsReply)
		first := time.Since(began)
		t.Logf("%s: %d Message-IDs in %v, first reply after %v", name, len(lister.block()),
			time.Since(began).Round(time.Millisecond), first.Round(10*time.Microsecond))
	}
	list("one hour", "*", now.Add(-time.Hour))
	list("one day", "*", now.Add(-24*time.Hour))
	list("everything", "*", now.Add(-2*span))
	list("everything, again", "*", now.Add(-2*span))
	list("everything, no matching group", "other.*", now.Add(-2*span))

	s.measureBeside(t, "alone", func() { time.Sleep(5 * time.Second) })
	s.measureBeside(t, "beside NEWNEWS for everything", func() {
		for began := time.Now(); time.Since(began) < 5*time.Second; {
			list("everything, under load", "*", now.Add(-2*span))
		}
	})
	// The same for a command of every newsreader, to compare.
	s.measureBeside(t, "beside LISTGROUP", func() {
		for began := time.Now(); time.Since(began) < 5*time.Second; {
			if err := lister.raw.SetDeadline(time.Now().Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			lister.do("LISTGROUP "+carriedGroup, 211)
			t.Logf("LISTGROUP: %d numbers", len(lister.block()))
		}
	})
	s.measureBeside(t, "alone again", func() { time.Sleep(5 * time.Second) })
}

// seedHistory files rows straight into the metadata store, with tokens the
// site's buffer has not overwritten.
func seedHistory(t *testing.T, s *testSite, rows int, now time.Time, span time.Duration) {
	t.Helper()
	s.file("<first@example.net>", carriedGroup, "body\r\n")
	first, err := s.history.Lookup(t.Context(), "<first@example.net>")
	if err != nil {
		t.Fatal(err)
	}
	const writers = 256
	var wait sync.WaitGroup
	next := make(chan int, writers)
	for range writers {
		wait.Go(func() {
			for i := range next {
				at := now.Add(-span + span/time.Duration(rows)*time.Duration(i))
				entry := metadata.Article{History: metadata.History{
					MessageID: fmt.Sprintf("<seed-%d.0123456789abcdef@news.example.net>", i), PostedAt: at, ArrivedAt: at,
				}}
				if i%10 != 0 {
					names := []string{carriedGroup}
					if i%4 == 0 {
						names = append(names, emptyGroup)
					}
					entry.Body = &metadata.BodyMetadata{
						Token:      spool.Token{BufferID: first.Body.Token.BufferID, Position: 1<<40 + int64(i)*4096, Length: 3000},
						Newsgroups: names, FiledGroups: names,
						Headers: metadata.Headers{
							From: "A Poster of Average Name <poster@example.net>", Date: at.Format(time.RFC1123Z),
							Subject: "Re: A subject of about the usual length for a thread", Newsgroups: carriedGroup,
						},
					}
				}
				if err := s.history.File(context.Background(), entry, ""); entry.Body != nil && err != nil {
					t.Error(err)
				} else if entry.Body == nil {
					if err := s.history.Remember(context.Background(), entry.History); err != nil {
						t.Error(err)
					}
				}
			}
		})
	}
	for i := range rows {
		next <- i
	}
	close(next)
	wait.Wait()
	if t.Failed() {
		t.FailNow()
	}
}

// measureBeside reports, for the time run takes, how many articles four
// feeds file, and how long another reader waits for STAT and OVER, while a
// sync runs each second as in the daemon.
func (s *testSite) measureBeside(t *testing.T, name string, run func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var wait sync.WaitGroup
	var filed [4]int
	for feed := range filed {
		wait.Go(func() {
			for ctx.Err() == nil {
				id := fmt.Sprintf("<%d-%d-%d@example.net>", feed, filed[feed], time.Now().UnixNano())
				disposition, err := s.admission.File(context.Background(),
					admission.Transfer{Peer: feedPeer, Identities: []string{feedIdentity}, PathIdentity: pathIdentity},
					id, []byte(feedArticle(id, carriedGroup, "body\r\n")))
				if disposition != counters.TransferAccepted {
					t.Errorf("file: %v, %v", disposition, err)
					return
				}
				filed[feed]++
			}
		})
	}
	pending := 0
	wait.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			if err := s.history.Sync(ctx); err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
			if s.history.CheckpointPending() {
				pending++
			}
		}
	})
	other := s.reader()
	var waits []time.Duration
	wait.Go(func() {
		other.do("GROUP "+emptyGroup, 211)
		for ctx.Err() == nil {
			began := time.Now()
			other.do("LAST", 422)
			other.doBlock("LIST ACTIVE", "215 List of newsgroups follows")
			waits = append(waits, time.Since(began))
		}
	})
	began := time.Now()
	run()
	elapsed := time.Since(began)
	cancel()
	wait.Wait()
	slices.Sort(waits)
	total := filed[0] + filed[1] + filed[2] + filed[3]
	t.Logf("%s: filed %.0f articles/s; other reader LAST and LIST ACTIVE median %v, 99%% %v, longest %v; %d syncs left a checkpoint pending",
		name, float64(total)/elapsed.Seconds(), waits[len(waits)/2], waits[len(waits)*99/100], waits[len(waits)-1], pending)
}
