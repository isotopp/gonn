package readerapi_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/userdb"
	"github.com/isotopp/gonn/internal/weblogin"
)

// BenchmarkMenu makes a menu of unread articles, with the files in the cache
// of the system. The group has as many read ones before them. An article has
// about 3 KB, and 20 of them are a thread, so some threads began with read
// articles.
//
// With rules, the user has the most rules and noted posts there can be. Each
// rule has a long pattern of its own. Some match here, to select or to hide.
func BenchmarkMenu(b *testing.B) {
	for _, unread := range []int{1000, 5000} {
		for _, rules := range []int{0, userdb.MaxRules} {
			b.Run(fmt.Sprintf("%d/rules=%d", unread, rules), func(b *testing.B) { benchmarkMenu(b, unread, rules) })
		}
	}
}

// addRules adds rules and own posts for a benchmark.
func addRules(b *testing.B, db *userdb.DB, count int) {
	b.Helper()
	if count == 0 {
		return
	}
	for i := range count {
		rule := userdb.Rule{Effect: userdb.Hide, Field: userdb.BySubject, Value: fmt.Sprintf("Thread %d für alle to read", i)}
		switch i % 4 {
		case 0:
			rule.Effect = userdb.Select
		case 1:
			rule.Field, rule.Value = userdb.ByAuthor, fmt.Sprintf("author.%d@example.net", i)
		case 2:
			rule.Field, rule.Value = userdb.ByThread, fmt.Sprintf("<%08d.bench@news.example.net>", i)
		}
		rule.Groups = fmt.Sprintf("*,!comp.%d.*", i)
		for j := 0; len(rule.Groups) < 480; j++ {
			rule.Groups += fmt.Sprintf(",!alt.%d.*", j)
		}
		if _, err := db.AddRule(b.Context(), rule); err != nil {
			b.Fatal(err)
		}
	}
	for i := range userdb.MaxOwnPosts {
		if err := db.AddOwnPost(b.Context(), fmt.Sprintf("<%08d.mine@news.example.net>", i)); err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkMenu(b *testing.B, unread, rules int) {
	s, manager := newShelf(b, 64<<20)
	defer s.close()
	start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	const threads = 50 // That have new articles at the same time.
	id := func(i int) string { return fmt.Sprintf("<%08d.bench@news.example.net>", i) }
	var filing sync.WaitGroup
	for i := range 2 * unread {
		var parents []string
		for back := 1; back <= i/threads%20; back++ {
			parents = append([]string{id(i - back*threads)}, parents...)
		}
		article := "Path: news.example!feed.example.org!upstream.example!not-for-mail\n" +
			"From: =?utf-8?Q?J=C3=BCrgen_Example?= <juergen@example.net>\nNewsgroups: local.talk\n" +
			fmt.Sprintf("Subject: Re: Thread %d =?utf-8?Q?f=C3=BCr_alle?= to read\n", i/(20*threads)*threads+i%threads) +
			"Date: " + start.Add(time.Duration(i)*time.Minute).Format(time.RFC1123Z) + "\nMessage-ID: " + id(i) + "\n" +
			"References: " + strings.Join(parents, "\n ") + "\nMIME-Version: 1.0\nContent-Type: text/plain; charset=utf-8\n" +
			"User-Agent: Example/1.0\nX-Trace: news.example 1234567890\n\n" + strings.Repeat("A line of text that somebody wrote, as long as most are.\n", 40)
		token := s.store(article)
		filing.Go(func() { s.record(id(i), token, []string{"local.talk"}, nil) })
		if i%200 == 199 {
			filing.Wait() // So that numbers nearly follow the dates.
		}
	}
	filing.Wait()

	dir := b.TempDir()
	account := "users:\n  - {username: " + username + ", account-id: " + accountID + ", groups: local.*, verifier: '" + verifier + "'}\n"
	if err := os.WriteFile(filepath.Join(dir, reader.AccountsFile), []byte(account), 0o600); err != nil {
		b.Fatal(err)
	}
	accounts, err := reader.ReadAccounts(dir)
	if err != nil {
		b.Fatal(err)
	}
	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: "local.talk"}})
	if err != nil {
		b.Fatal(err)
	}
	users := userdb.Open(filepath.Join(dir, "users"))
	defer users.Close()
	db, err := users.Borrow(b.Context(), accountID)
	if err != nil {
		b.Fatal(err)
	}
	if err := db.AddSession(b.Context(), sha256.Sum256(make([]byte, 32)), fmt.Sprintf("%x", sha256.Sum256([]byte(verifier)))); err != nil {
		b.Fatal(err)
	}
	if err := db.ChangeMarks(b.Context(), []userdb.Change{{
		Group: userdb.Group{Name: "local.talk", Low: 1, High: int64(2 * unread)}, Read: []userdb.Range{{First: 1, Last: int64(unread)}},
	}}); err != nil {
		b.Fatal(err)
	}
	addRules(b, db, rules)
	db.Return()
	query := ""
	if rules > 0 {
		query = "?show=hidden" // All articles, so that the work is the same.
	}
	handler := readerapi.New(readerapi.Options{
		Readers: reader.New(reader.Options{Articles: s, Storage: manager}, reader.Settings{Accounts: accounts, Catalogue: catalogue}),
		Users:   users, Logins: weblogin.New(loginguard.New(loginguard.Options{}, nil, nil), nil),
	})

	b.ReportAllocs()
	size := 0
	for b.Loop() {
		r := httptest.NewRequestWithContext(b.Context(), "GET", "https://news.example"+menuPath("local.talk", query), nil)
		r.Header.Set("Cookie", "__Secure-gonn-session="+accountID+"."+strings.Repeat("A", 43))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if size = w.Body.Len(); w.Code != http.StatusOK || strings.Count(w.Body.String(), `"state"`) != unread {
			b.Fatalf("%d with %d bytes", w.Code, size)
		}
	}
	b.ReportMetric(float64(size), "B/answer")
}
