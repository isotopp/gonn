package main

import (
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/spamdesk"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/storage"
)

func checkingDaemon(t *testing.T) *daemon {
	t.Helper()
	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: "local.test"}})
	if err != nil {
		t.Fatal(err)
	}
	s := &daemon{spam: spamfilter.New(spamfilter.DefaultSettings())}
	s.spamRules = spamdesk.NewRuleBook(t.TempDir(), s.spam, &s.mu)
	s.admission = admission.New(admission.Options{Site: t.TempDir(), Groups: catalogue, Storage: storage.Fixed(storage.Configuration{}, nil, nil), Spam: s.spam})
	s.desk = spamdesk.New(spamdesk.Options{Admission: s.admission, PathIdentity: func() string { return s.config().PathIdentity }})
	return s
}

func TestAnUnknownPartOfACheckedRule(t *testing.T) {
	t.Parallel()
	if _, err := checkingDaemon(t).checkSpamRule(t.Context(), []string{"since=x"}); err == nil {
		t.Error("an unknown part was taken")
	}
}

// Somebody types a pattern that never ends in other engines. gonn answers soon, and
// commands that need the daemon's mutex do not wait for it.
func TestACheckHoldsUpNobody(t *testing.T) {
	t.Parallel()
	s := checkingDaemon(t)
	text := "article=Path: news.example.org!not-for-mail\nFrom: Eve <eve@example.org>\nNewsgroups: local.test\nSubject: x\n" +
		"Date: Wed, 30 Dec 2026 11:25:01 +0000\nMessage-ID: <a1@example.org>\n\n" + strings.Repeat("a", 64<<10)
	done := make(chan spamdesk.RuleCheck)
	began := time.Now()
	go func() {
		answer, _ := s.checkSpamRule(t.Context(), []string{"name=a", "field=body", "pattern=(a?){240}(a+)+b", text})
		done <- answer
	}()
	tries, held := 0, 0
	for {
		select {
		case answer := <-done:
			if answer.Article == nil || answer.Article.Problem != "" || answer.Article.Place != nil {
				t.Errorf("%+v", answer.Article)
			}
			// Nobody else has the mutex, so this does not depend on how busy the machine is.
			if took := time.Since(began); took > time.Minute || held > tries/2 {
				t.Errorf("the check took %s, and held the mutex at %d of %d looks", took, held, tries)
			}
			return
		default:
		}
		if tries++; s.mu.TryLock() {
			s.mu.Unlock()
		} else {
			held++
		}
		time.Sleep(100 * time.Microsecond)
	}
}
