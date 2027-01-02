package main

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/spamdesk"
	"github.com/isotopp/gonn/internal/spamfilter"
)

// These run under the daemon's mutex, from their beginning to their end.
var underTheMutex = strings.Fields(`
	admin.access admin.add admin.disable admin.enable admin.remove admin.rotate
	config.set config.show
	controlkey.defaults controlkey.disable controlkey.enable controlkey.list controlkey.pattern controlkey.remove
	group.junk.add group.junk.remove group.unknown.junk
	moderators.address moderators.clear moderators.set motd.clear motd.set
	peer.inbound.remove peer.inbound.set peer.outbound.remove peer.outbound.set
	peer.legacy.inbound.remove peer.legacy.inbound.set peer.legacy.outbound.remove peer.legacy.outbound.set
	peer.list peer.pause peer.resume peer.spam
	peer.subscription.limit peer.subscription.request peer.subscription.show
	peer.user.add peer.user.list peer.user.remove peer.user.rotate
	reload
	spam.rule.add spam.rule.remove spam.rule.set
	user.add user.disable user.enable user.groups user.limit user.list user.moderates user.remove user.rotate`)

// These begin without the mutex, and take it themselves for a part of their work.
var takeTheMutex = strings.Fields(`
	config.sources controlkey.refresh group.junk.disable group.junk.enable group.junk.list group.junk.plan
	mail.check moderators.show motd.show spam.rule.list spam.settings spam.status stats`)

// These keep the posts of readers out.
var holdPosts = strings.Fields(`
	config.set controlmsg.apply-checkgroups controlmsg.approve
	group.add group.apply group.describe group.moderate group.remove group.unknown.create group.unknown.create-like
	moderators.clear moderators.set reload
	user.add user.disable user.enable user.groups user.limit user.moderates user.remove user.rotate`)

// This one does so because it runs config.set.
var holdPostsBelow = []string{"group.junk.disable"}

// Each action takes the locks that it had when somebody last thought about it. An action
// that is not in the lists above takes none before it looks at its arguments. The daemon
// of this test has nothing but the locks, so an action ends with an error or a panic once
// it has them.
func TestTheLocksOfEachAction(t *testing.T) {
	onlyLocks := func() *daemon {
		s := &daemon{site: t.TempDir(), readerCore: reader.New(reader.Options{}, reader.Settings{}), spam: spamfilter.New(spamfilter.DefaultSettings())}
		s.spamRules = spamdesk.NewRuleBook(s.site, s.spam, &s.mu)
		s.desk = spamdesk.New(spamdesk.Options{Rules: s.spamRules, PathIdentity: func() string { return s.config().PathIdentity }})
		return s
	}
	for _, name := range control.ActionNames() {
		request := control.Request{Action: name}

		// A post is being filed, and whoever asks does not wait for it.
		s := onlyLocks()
		release, err := s.readerCore.HoldPosts(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		gone, stop := context.WithCancel(t.Context())
		stop()
		_, waited := beginAction(gone, s, request)
		if want := slices.Contains(holdPosts, name) || slices.Contains(holdPostsBelow, name); waited != want {
			t.Errorf("%s holds posts: %v; want %v", name, waited, want)
		}
		release()

		s = onlyLocks() // A panic can leave the mutex locked.
		s.mu.Lock()
		done := make(chan struct{})
		go func() {
			defer close(done)
			beginAction(gone, s, request)
		}()
		waits := waitsForTheMutex(t, done)
		s.mu.Unlock()
		<-done
		if want := slices.Contains(underTheMutex, name) || slices.Contains(takeTheMutex, name); waits != want {
			t.Errorf("%s waits for the mutex: %v; want %v", name, waits, want)
		}
	}
	for _, name := range slices.Concat(underTheMutex, takeTheMutex, holdPosts, holdPostsBelow) {
		if _, found := control.ActionOf(name); !found {
			t.Errorf("there is no action %s", name)
		}
	}
}

// beginAction runs an action, and says whether it gave up because of a post.
func beginAction(ctx context.Context, s *daemon, request control.Request) (failure any, post bool) {
	defer func() {
		if missing := recover(); missing != nil {
			failure = missing
		}
	}()
	_, err := s.run(ctx, control.ByCommand, request)
	return err, err != nil && strings.Contains(err.Error(), "a reader's post that is being filed")
}

// waitsForTheMutex reports whether beginAction waits for the daemon's mutex, or else is
// done. To publish the settings after an action does not count.
func waitsForTheMutex(t *testing.T, done <-chan struct{}) bool {
	t.Helper()
	all := make([]byte, 1<<20)
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		select {
		case <-done:
			return false
		default:
		}
		for stack := range strings.SplitSeq(string(all[:runtime.Stack(all, true)]), "\n\n") {
			state, _, _ := strings.Cut(stack, "\n")
			if strings.Contains(stack, ".beginAction(") && strings.Contains(state, "[sync.Mutex.Lock") {
				return !strings.Contains(stack, ".publishSessionSettings(")
			}
		}
	}
	t.Fatal("the action neither ends nor waits")
	return false
}
