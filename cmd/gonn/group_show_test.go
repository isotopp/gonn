package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/submission"
)

func TestGroupShow(t *testing.T) {
	t.Parallel()
	catalogue, err := groups.NewCatalogue([]groups.Group{
		{Name: "local.review", Moderated: true, Description: "Reviewed posts"}, {Name: "local.test"}, {Name: "spam.review", Moderated: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	subscription := func(allowed, requested string) peers.Subscription {
		effective, err := peers.CompileEffectiveSubscription(allowed, requested)
		if err != nil {
			t.Fatal(err)
		}
		return peers.Subscription{Allowed: allowed, Requested: requested, Effective: effective}
	}
	outbound := func() *peers.Outbound {
		return &peers.Outbound{Address: "192.0.2.1:563", Username: "gonn", Password: "secret"}
	}
	registry, err := peers.NewRegistry([]peers.Peer{
		{Name: "downstream", Outbound: outbound(), Subscription: subscription("*", "*")},
		{Name: "slow", Outbound: outbound(), OutboundPaused: true, Subscription: subscription("*", "local.review")},
		{Name: "limited", Outbound: outbound(), Subscription: subscription("comp.*", "*")},
		{Name: "source", Subscription: subscription("*", "*")}, // We send it nothing.
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := moderators.Parse([]byte("local.*:%s@example.net\n"))
	if err != nil {
		t.Fatal(err)
	}
	stored := storage.Fixed(storage.Configuration{Rules: []storage.RuleSettings{
		{Name: "no-spam", Groups: "spam.*", Destination: "trash"}, {Name: "default", Groups: "*", Destination: "default"},
	}}, nil, nil)
	s := &daemon{admission: admission.New(admission.Options{Site: t.TempDir(), Groups: catalogue}), peers: registry, moderators: list, storage: stored}

	details, err := s.showGroup([]string{"local.review"})
	if err != nil {
		t.Fatal(err)
	}
	// The tests of the web admin app use this answer.
	example, err := os.ReadFile(filepath.Join("..", "..", "internal", "adminapi", "examples", "group-uses.json"))
	if err != nil {
		t.Fatal(err)
	}
	answer, err := json.Marshal(details)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if json.Unmarshal(answer, &got) != nil || json.Unmarshal(example, &want) != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the answer is not the example:\n%s", answer)
	}

	text := func(name string) string {
		t.Helper()
		details, err := s.showGroup([]string{name})
		if err != nil {
			t.Fatal(err)
		}
		return details.Text()
	}
	const off = " (gonn sends no mail, since mail.server is not set)"
	for name, want := range map[string]string{
		"local.review": "local.review\ndescription: Reviewed posts\nmoderation: moderated (wrapped)\nmoderator address: local-review@example.net" + off +
			"\narticles: by rule default to metabuf default\npeers that get it: downstream, slow (paused)\n",
		"local.test": "local.test\ndescription: none\nmoderation: unmoderated\narticles: by rule default to metabuf default\npeers that get it: downstream\n",
		"spam.review": "spam.review\ndescription: none\nmoderation: moderated (wrapped)\nmoderator address: none (no line of the moderators list matches spam.review)" +
			"\narticles: by rule no-spam to trash, so they are not stored\npeers that get it: downstream\n",
	} {
		if got := text(name); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, want)
		}
	}
	s.mail = submission.Settings{Address: "mail.example.net:25"}
	if got := text("local.review"); !strings.Contains(got, "moderator address: local-review@example.net\n") {
		t.Errorf("with mail:\n%s", got)
	}
	s.moderators = moderators.List{}
	if got := text("local.review"); !strings.Contains(got, "moderator address: none ("+noModerators+")\n") {
		t.Errorf("without a list:\n%s", got)
	}
	if _, err := s.showGroup([]string{"local.none"}); err == nil || err.Error() != `group "local.none" is not carried` {
		t.Errorf("a group that is not there: %v", err)
	}
}
