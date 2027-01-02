package reader_test

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/submission"
)

const (
	username = "alice"
	secret   = "alice-fixture-password"
)

// noDelivery stands in for outbound delivery.
type noDelivery struct{}

func (noDelivery) Enqueue(string, article.Parsed, spool.Token, time.Time) {}
func (noDelivery) ExpireQueues(time.Time) (int, error)                    { return 0, nil }

// core is a reader core over a site in a temporary directory, with one
// account that sees local.* without local.hidden. No test here has a
// connection; what NNRP makes of the core is tested in internal/nntp.
type core struct {
	*reader.Service
	t         *testing.T
	dir       string
	settings  reader.Settings
	admission *admission.Service
	state     *admissionstate.Tracker
	syncErr   error
}

func newCore(t *testing.T) *core {
	t.Helper()
	c := &core{t: t, dir: t.TempDir(), state: admissionstate.New(nil)}
	storageDir := filepath.Join(c.dir, "storage")
	if err := os.Mkdir(storageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	controls, err := metadata.Open(t.Context(), filepath.Join(storageDir, metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controls.Close() })
	history := articlestest.Open(t, storageDir, articles.Options{})
	if err := spool.Create(filepath.Join(storageDir, "default.cycbuff"), 1<<20); err != nil {
		t.Fatal(err)
	}
	manager, err := storage.Open(c.dir, storageDir, spool.Options{}, history)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	catalogue, err := groups.NewCatalogue([]groups.Group{
		{Name: "local.open", Description: "Open"}, {Name: "local.hidden", Description: "Hidden"},
		{Name: "local.moderated", Moderated: true}, {Name: "local.other"},
	})
	if err != nil {
		t.Fatal(err)
	}
	c.admission = admission.New(admission.Options{
		Site: c.dir, History: history, Controls: controls, Storage: manager, Delivery: noDelivery{},
		Articles: site.DefaultArticleSettings(), Groups: catalogue, State: c.state,
	})
	c.settings = reader.Settings{Catalogue: catalogue, PathIdentity: "news.example", ComplaintsTo: "abuse@example.net"}
	c.Service = reader.New(reader.Options{
		Admission: c.admission, Articles: history, Storage: manager,
		SyncNow: func(context.Context) error { return c.syncErr },
	}, c.settings)
	c.change("user.add", username, "local.*,!local.hidden", secret)
	return c
}

// change runs a command on the accounts and publishes them.
func (c *core) change(action string, args ...string) {
	c.t.Helper()
	if c.settings.Accounts == nil {
		c.settings.Accounts = reader.Accounts{}
	}
	next, err := c.settings.Accounts.Change(c.dir, action, args)
	if err != nil {
		c.t.Fatal(err)
	}
	c.settings.Accounts = next
	c.Publish(c.settings)
}

func (c *core) login() reader.Identity {
	c.t.Helper()
	identity, ok := c.Login(username, secret)
	if !ok {
		c.t.Fatal("login refused")
	}
	return identity
}

func (c *core) view(identity reader.Identity) *reader.View {
	c.t.Helper()
	view, ok := c.View(identity)
	if !ok {
		c.t.Fatal("no view for a valid identity")
	}
	return view
}

func postTo(newsgroups, id string) reader.Post {
	return reader.Post{Raw: []byte("From: Alice <alice@example.net>\r\nNewsgroups: " + newsgroups +
		"\r\nSubject: Post\r\nMessage-ID: " + id + "\r\n\r\nText\r\n")}
}

// An identity lives until its account is disabled or removed, or gets a new
// password, and can be kept as the account ID and the password mark.
func TestIdentity(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	for _, login := range [][2]string{{username, "wrong"}, {"nobody", secret}} {
		if _, ok := c.Login(login[0], login[1]); ok {
			t.Errorf("login %q accepted", login)
		}
	}
	if _, ok := c.View(reader.Identity{}); ok {
		t.Error("the zero identity has a view")
	}
	identity := c.login()
	id, mark := identity.AccountID(), identity.PasswordMark()
	if identity.Username() != username || id != c.settings.Accounts[username].AccountID {
		t.Errorf("identity of %q with ID %q", identity.Username(), id)
	}
	if strings.Contains(c.settings.Accounts[username].Verifier, mark) {
		t.Error("the mark is part of the verifier")
	}
	valid := func(step string, want bool) {
		t.Helper()
		if _, ok := c.View(identity); ok != want {
			t.Errorf("%s: view %v; want %v", step, ok, want)
		}
		resumed, ok := c.Resume(id, mark)
		if ok != want || ok && resumed != identity {
			t.Errorf("%s: resumed %v as %q; want %v", step, ok, resumed.Username(), want)
		}
		_, err := c.Post(t.Context(), identity, postTo("local.open", "<"+strings.ReplaceAll(step, " ", "-")+"@example.net>"))
		if (err == nil) != want {
			t.Errorf("%s: post %v; want accepted %v", step, err, want)
		}
	}
	valid("login", true)
	if _, ok := c.Resume(id, identity.Username()); ok {
		t.Error("resumed with a wrong mark")
	}
	if _, ok := c.Resume("", mark); ok {
		t.Error("resumed without an account ID")
	}
	c.change("user.disable", username)
	if _, ok := c.Login(username, secret); ok {
		t.Error("login to a disabled account")
	}
	valid("disabled", false)
	c.change("user.enable", username)
	valid("enabled", false)
	again := func(step string) {
		t.Helper()
		identity = c.login()
		if identity.AccountID() != id || identity.PasswordMark() == mark {
			t.Errorf("%s: a login must keep the account ID and get another mark", step)
		}
		mark = identity.PasswordMark()
		valid("login when "+step, true)
	}
	again("enabled")
	// Disabling ends an identity also if nobody uses it meanwhile.
	c.change("user.disable", username)
	c.change("user.enable", username)
	valid("enabled unnoticed", false)
	again("enabled unnoticed")
	c.change("user.groups", username, "local.*")
	valid("other groups", true)
	c.change("user.rotate", username, secret)
	valid("rotated", false)
	again("rotated")
	c.change("user.remove", username)
	valid("removed", false)
	c.change("user.add", username, "local.*", secret)
	valid("added again", false)
}

// Groups and articles are found only where the account may see them.
func TestViewShowsOnlyVisibleGroups(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	ctx := t.Context()
	c.change("user.add", "staff", "*", "staff-fixture-password")
	staff, ok := c.Login("staff", "staff-fixture-password")
	if !ok {
		t.Fatal("login refused")
	}
	for id, newsgroups := range map[string]string{"<both@example.net>": "local.hidden,local.open", "<hidden@example.net>": "local.hidden"} {
		if _, err := c.Post(ctx, staff, postTo(newsgroups, id)); err != nil {
			t.Fatal(err)
		}
	}

	view := c.view(c.login())
	var names []string
	for group := range view.Groups() {
		names = append(names, group.Name)
	}
	if !slices.Equal(names, []string{"local.moderated", "local.open", "local.other"}) {
		t.Errorf("visible groups %q", names)
	}
	for _, name := range []string{"local.hidden", "local.unknown", ""} {
		if _, ok := view.Group(name); ok {
			t.Errorf("group %q is visible", name)
		}
	}
	group, _ := view.Group("local.open")
	if summary, err := group.Summary(ctx); err != nil || summary.Count != 1 || summary.High != 1 || group.Description != "Open" {
		t.Errorf("summary %+v, %v of group %+v", summary, err, group.Group)
	}

	byNumber, err := group.Article(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	byID, err := view.Article(ctx, "<both@example.net>")
	if err != nil || !bytes.Equal(byID.Raw, byNumber.Raw) {
		t.Fatalf("by Message-ID: %v, the same article %v", err, bytes.Equal(byID.Raw, byNumber.Raw))
	}
	if want := []articles.GroupMembership{{Group: "local.open", Number: 1}}; !slices.Equal(byID.Groups, want) || !slices.Equal(byNumber.Groups, want) {
		t.Errorf("groups %v and %v; want %v", byID.Groups, byNumber.Groups, want)
	}
	if header := string(byID.Header()); !strings.HasSuffix(header, "\r\nXref: news.example local.open:1\r\n") {
		t.Errorf("header\n%s", header)
	}
	if source := byID.Source(); !bytes.Equal(source, append(append(byID.Header(), "\r\n"...), "Text\r\n"...)) {
		t.Errorf("source\n%s", source)
	}
	for id, want := range map[string][]articles.GroupMembership{"<both@example.net>": byID.Groups, "<hidden@example.net>": nil, "<unknown@example.net>": nil} {
		if numbers, err := view.Numbers(ctx, id); err != nil || !slices.Equal(numbers, want) {
			t.Errorf("numbers of %s: %v, %v; want %v", id, numbers, err, want)
		}
	}
	for name, c := range map[string]struct {
		view *reader.View
		want bool
	}{"the poster": {c.view(staff), true}, "another account": {view, false}, "no account": {c.FullView(), false}} {
		if can, err := c.view.CanCancel(ctx, "<both@example.net>"); err != nil || can != c.want {
			t.Errorf("%s can cancel: %v, %v; want %v", name, can, err, c.want)
		}
	}
	if _, err := group.Article(ctx, 2); !errors.Is(err, reader.ErrNoArticle) {
		t.Errorf("number without an article: %v", err)
	}
	for _, id := range []string{"<hidden@example.net>", "<unknown@example.net>"} {
		if _, err := view.Article(ctx, id); !errors.Is(err, reader.ErrNoArticle) {
			t.Errorf("%s: %v; want no article", id, err)
		}
	}
	if found, err := c.FullView().Article(ctx, "<hidden@example.net>"); err != nil || len(found.Groups) != 1 {
		t.Errorf("the full view: %v, %v", found.Groups, err)
	}
}

// An account sees the control groups that its pattern selects, and nobody can
// post there, also if groups.yaml names one. A reader's cancel is filed there.
func TestControlGroups(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	ctx := t.Context()
	var err error
	if c.settings.Catalogue, err = c.settings.Catalogue.WithGroup(groups.Group{Name: "control.cancel", Moderated: true, Description: "Ours"}); err != nil {
		t.Fatal(err)
	}
	controlGroups := func(view *reader.View) []string {
		var names []string
		for group := range view.Groups() {
			if !strings.HasPrefix(group.Name, "control.") {
				continue
			}
			names = append(names, group.Name)
			if group.Posting() != reader.PostingClosed || group.Moderated || group.Description == "" {
				t.Errorf("%+v, posting %v", group.Group, group.Posting())
			}
		}
		return names
	}
	for pattern, want := range map[string][]string{
		"*":                      {"control.cancel", "control.checkgroups", "control.newgroup", "control.rmgroup"},
		"local.*":                nil,
		"local.*,control.cancel": {"control.cancel"},
	} {
		c.change("user.groups", username, pattern)
		if got := controlGroups(c.view(c.login())); !slices.Equal(got, want) {
			t.Errorf("%q sees %q; want %q", pattern, got, want)
		}
	}
	if got := controlGroups(c.FullView()); len(got) != 4 {
		t.Errorf("the feeds see %q", got)
	}

	c.change("user.groups", username, "local.*,control.cancel")
	identity := c.login()
	const target, cancel = "<target@example.net>", "<cancel@example.net>"
	if _, err := c.Post(ctx, identity, postTo("local.open", target)); err != nil {
		t.Fatal(err)
	}
	control := postTo("local.open", cancel)
	control.Raw = append([]byte("Control: cancel "+target+"\r\n"), control.Raw...)
	if _, err := c.Post(ctx, identity, control); err != nil {
		t.Fatal(err)
	}
	view := c.view(identity)
	if _, err := view.Article(ctx, target); !errors.Is(err, reader.ErrNoArticle) {
		t.Errorf("the cancelled article: %v", err)
	}
	if got, err := view.Numbers(ctx, cancel); err != nil || !slices.Equal(got, []articles.GroupMembership{{Group: "control.cancel", Number: 1}}) {
		t.Errorf("the cancel is in %v, %v", got, err)
	}
	for _, newsgroups := range []string{"control.cancel", "local.open,control.cancel"} {
		if _, err := c.Post(ctx, identity, postTo(newsgroups, "<refused@example.net>")); !errors.Is(err, admission.ErrPostProhibited) {
			t.Errorf("post to %s: %v", newsgroups, err)
		}
	}
}

// A post needs only the client's address, and is filed under the account.
func TestPostNamesTheClient(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	const id = "<posted@example.net>"
	identity := c.login()
	post := postTo("local.open", id)
	post.Client = netip.MustParseAddr("::ffff:127.0.0.1")
	if posted, err := c.Post(t.Context(), identity, post); err != nil || posted != (reader.Posted{MessageID: id}) {
		t.Fatalf("posted %+v, %v", posted, err)
	}
	found, err := c.view(identity).Article(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	header := string(found.Header())
	if !strings.Contains(header, "127.0.0.1") || strings.Contains(header, "ffff") || !strings.Contains(header, "abuse@example.net") {
		t.Errorf("the trace does not name the client and the complaints address:\n%s", header)
	}
	if timed := c.admission.Counters().ReaderPosts.Count; timed != 1 {
		t.Errorf("%d posts timed; want 1", timed)
	}
}

// A refusal has the text for the poster; a local failure does not tell its
// cause, but wraps it.
func TestPostErrors(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	identity := c.login()
	posts := 0
	post := func(newsgroups string) (reader.Posted, *reader.PostError) {
		t.Helper()
		posts++
		posted, err := c.Post(t.Context(), identity, postTo(newsgroups, "<post-"+strings.Repeat("x", posts)+"@example.net>"))
		refused, ok := errors.AsType[*reader.PostError](err)
		if !ok {
			t.Fatalf("post to %s: %v; want a PostError", newsgroups, err)
		}
		return posted, refused
	}

	if posted, err := post("local.hidden"); err.Temporary || err.Error() != "posting is prohibited in one or more destinations" || posted.ToModerator {
		t.Errorf("hidden group: %+v, %+v", posted, err)
	}
	if posted, err := post("local.moderated"); err.Temporary || !errors.Is(err, submission.ErrOff) ||
		err.Error() != "this site does not send mail to moderators" || !posted.ToModerator {
		t.Errorf("mail off: %+v, %+v", posted, err)
	}

	c.settings.PostLimits = postlimit.Limits{Posts: 1}
	c.Publish(c.settings)
	c.syncErr = errors.New("disk on fire")
	if _, err := post("local.open"); !err.Temporary || err.Error() != "posting temporarily unavailable" || !errors.Is(err, c.syncErr) {
		t.Errorf("failed sync: %+v", err)
	}
	c.syncErr = nil
	// The post that was filed but not synced counts.
	_, err := post("local.open")
	if over, ok := errors.AsType[*postlimit.Exceeded](err); !ok || err.Temporary || over.Limit != 1 {
		t.Errorf("over the limit: %+v", err)
	}
	c.settings.PostLimits = postlimit.Limits{}
	c.Publish(c.settings)
	c.state.SetLowSpace("test", 0, 0)
	if _, err := post("local.open"); !err.Temporary {
		t.Errorf("admission stopped: %+v", err)
	}
}

// What was filed, or went to a moderator, is noted under the account, also if
// the poster is not told that it worked. What was refused is not.
func TestPostsAreNoted(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	identity := c.login()
	var noted []string
	c.NotePosts(func(ctx context.Context, accountID, messageID string) {
		if accountID != identity.AccountID() || ctx.Err() != nil {
			t.Errorf("noted for the account %q, %v", accountID, ctx.Err())
		}
		noted = append(noted, messageID)
	})
	post := func(newsgroups, id string) { _, _ = c.Post(t.Context(), identity, postTo(newsgroups, id)) }
	post("local.open", "<filed@example.net>")
	post("local.open", "<filed@example.net>")
	post("local.hidden", "<refused@example.net>")
	post("local.moderated", "<mail-off@example.net>")
	var err error
	if c.settings.Moderators, err = moderators.Parse([]byte("local.moderated:mod@example.net\n")); err != nil {
		t.Fatal(err)
	}
	c.settings.Mail = submission.Settings{Address: "127.0.0.1:1", From: "news@example.net"}
	c.Publish(c.settings)
	post("local.moderated", "<mailed@example.net>")
	c.syncErr = errors.New("disk on fire")
	post("local.open", "<unsynced@example.net>")
	if want := []string{"<filed@example.net>", "<mailed@example.net>", "<unsynced@example.net>"}; !slices.Equal(noted, want) {
		t.Errorf("noted %v; want %v", noted, want)
	}
}

// A post whose context has ended, as when its service is switched off during
// the upload, is not filed.
func TestAnEndedContextFilesNothing(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	identity := c.login()
	const id = "<ended@example.net>"
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Post(ended, identity, postTo("local.open", id)); err == nil {
		t.Error("post accepted after its context ended")
	}
	late := postTo("local.open", id)
	late.FileBy = time.Now().Add(-time.Second)
	if _, err := c.Post(t.Context(), identity, late); err == nil {
		t.Error("post accepted after its time to file")
	}
	if _, err := c.view(identity).Article(t.Context(), id); !errors.Is(err, reader.ErrNoArticle) {
		t.Errorf("article after the refusals: %v", err)
	}
}

// The posting status follows the mail settings and the moderators list.
func TestPostingStatus(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	identity := c.login()
	status := func(name string) reader.Posting {
		t.Helper()
		group, ok := c.view(identity).Group(name)
		if !ok {
			t.Fatalf("%s is not visible", name)
		}
		return group.Posting()
	}
	if open, moderated := status("local.open"), status("local.moderated"); open != reader.PostingOpen || moderated != reader.PostingClosed {
		t.Errorf("without mail: %v and %v", open, moderated)
	}
	list, err := moderators.Parse([]byte("local.*:%s@moderators.example\n"))
	if err != nil {
		t.Fatal(err)
	}
	c.settings.Moderators = list
	c.settings.Mail = submission.Settings{Address: "127.0.0.1:1"}
	c.Publish(c.settings)
	if moderated := status("local.moderated"); moderated != reader.PostingModerated {
		t.Errorf("with mail: %v", moderated)
	}
}

// Filed finds an article by the Message-ID the site gives a post, and answers
// only when it is on disk.
func TestFiled(t *testing.T) {
	t.Parallel()
	c := newCore(t)
	identity := c.login()
	id, err := c.view(identity).MessageID("post-1")
	if err != nil || id != "<post-1@news.example>" {
		t.Fatalf("the Message-ID %s, %v", id, err)
	}
	if filed, err := c.Filed(t.Context(), id); filed || err != nil {
		t.Errorf("before the post: %t, %v", filed, err)
	}
	if _, err := c.Post(t.Context(), identity, postTo("local.open", id)); err != nil {
		t.Fatal(err)
	}
	if filed, err := c.Filed(t.Context(), id); !filed || err != nil {
		t.Errorf("after the post: %t, %v", filed, err)
	}
	articles := site.DefaultArticleSettings()
	articles.MaxBytes = 4 << 20
	c.admission.PublishArticles(articles)
	if got := c.MaxArticleBytes(); got != 4<<20 {
		t.Errorf("the largest article has %d bytes", got)
	}
	c.syncErr = errors.New("disk on fire")
	filed, err := c.Filed(t.Context(), id)
	if refused, ok := errors.AsType[*reader.PostError](err); filed || !ok || !refused.Temporary {
		t.Errorf("not on disk: %t, %v", filed, err)
	}
	c.settings.PathIdentity = "gonn"
	c.Publish(c.settings)
	if id, err := c.view(identity).MessageID("post-1"); err == nil {
		t.Errorf("a site without a proper name gives %s", id)
	}
}
