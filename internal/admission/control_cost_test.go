package admission_test

import (
	"context"
	"database/sql/driver"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
)

// rowConnector counts the rows that queries return. It calls longRead each time that a
// query has returned its hundredth.
type rowConnector struct {
	driver.Connector
	mu       sync.Mutex
	rows     int
	longRead func()
}

func (c *rowConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &rowConn{Conn: conn, counter: c}, nil
}

func (c *rowConnector) reset(longRead func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rows, c.longRead = 0, longRead
}

func (c *rowConnector) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rows
}

type rowConn struct {
	driver.Conn
	counter *rowConnector
}

func (c *rowConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *rowConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
	if err != nil {
		return nil, err
	}
	return &countedRows{Rows: rows, counter: c.counter}, nil
}

func (c *rowConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, options)
}

type countedRows struct {
	driver.Rows
	counter *rowConnector
	read    int
}

func (r *countedRows) Next(row []driver.Value) error {
	if err := r.Rows.Next(row); err != nil {
		return err
	}
	r.read++
	r.counter.mu.Lock()
	r.counter.rows++
	longRead := r.counter.longRead
	r.counter.mu.Unlock()
	if r.read == 100 && longRead != nil {
		longRead()
	}
	return nil
}

// newCountedSite is a review site that counts the rows that it reads.
func newCountedSite(t *testing.T, limit int) (*reviewSite, *rowConnector) {
	t.Helper()
	dir, rows := t.TempDir(), &rowConnector{}
	controls, err := metadata.OpenWithOptions(t.Context(), filepath.Join(dir, "metadata.sqlite"), metadata.Options{
		Connector: func(base driver.Connector) driver.Connector {
			rows.Connector = base
			return rows
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controls.Close() })
	s := &reviewSite{t: t, dir: dir, history: articlestest.Open(t, dir, articles.Options{}), controls: controls, now: time.Unix(1740123000, 0)}
	s.start(limit)
	return s, rows
}

// fill makes n checkgroups with long scopes wait, which anybody can have made up.
func (s *reviewSite) fill(n int) {
	s.t.Helper()
	controls := make([]metadata.PendingControl, n)
	for i := range controls {
		scope := fmt.Sprintf("invented%d", i)
		controls[i] = metadata.PendingControl{
			Kind: "checkgroups", Scope: scope + different(998, " h", ""), MessageID: fmt.Sprintf("<fill%d@example.net>", i),
			Received: s.clock().Add(-time.Hour), Yields: 3,
			Checkgroups: &metadata.PendingCheckgroups{Groups: []groups.Group{{Name: scope + ".a"}}},
		}
	}
	if err := s.controls.ImportPendingControls(s.t.Context(), controls); err != nil {
		s.t.Fatal(err)
	}
}

// A message costs about the same beside a full list, whether that has 10 messages or many.
// It reads as many rows. The database can also look at many and return one, so the time
// counts too: the shortest of some, and only if it is long each time, since the machine can be busy.
func TestAFullListCostsAsMuchAsAShortOne(t *testing.T) {
	captureLog(t)
	day := time.Unix(1740000000, 0)
	cases := []struct {
		name string
		send func(s *reviewSite, i int)
	}{
		{"a newgroup without room", func(s *reviewSite, i int) {
			s.accept(fmt.Sprintf("<a%d@example.net>", i), fmt.Sprintf("newgroup new%d.a", i))
		}},
		{"a checkgroups without room", func(s *reviewSite, i int) {
			s.acceptCheckgroups(fmt.Sprintf("<b%d@example.net>", i), fmt.Sprintf("checkgroups new%d", i), day, fmt.Sprintf("new%d.a\tx\r\n", i))
		}},
		{"a newgroup in place of another message", func(s *reviewSite, i int) {
			s.accept(fmt.Sprintf("<c%d@example.net>", i), fmt.Sprintf("newgroup local.new%d", i))
		}},
		{"a checkgroups in place of another message", func(s *reviewSite, i int) {
			s.acceptCheckgroups(fmt.Sprintf("<d%d@example.net>", i), fmt.Sprintf("checkgroups local.x%d", i), day, fmt.Sprintf("local.x%d.a\tx\r\n", i))
		}},
	}
	measure := func(waiting int) (times []time.Duration, read []int) {
		s, rows := newCountedSite(t, waiting)
		s.carry("local.a")
		s.fill(waiting)
		s.accept("<first@example.net>", "newgroup first.a") // It looks at the whole list once.
		for _, test := range cases {
			best := time.Hour
			rows.reset(nil)
			for i := range 5 {
				start := time.Now()
				test.send(s, i)
				best = min(best, time.Since(start))
			}
			times, read = append(times, best), append(read, rows.count())
		}
		return times, read
	}
	for try := 1; ; try++ {
		short, few := measure(10)
		long, many := measure(2000)
		slow := false
		for i, test := range cases {
			if many[i] > few[i]+5 {
				t.Errorf("%s reads %d rows beside 2,000 messages, and %d beside 10", test.name, many[i], few[i])
			}
			if long[i] > 8*short[i] {
				slow = true
				t.Logf("%s takes %v beside 2,000 messages, and %v beside 10", test.name, long[i], short[i])
			}
		}
		if !slow {
			return
		}
		if try == 3 {
			t.Fatal("the time grows with the list")
		}
	}
}

// A genuine message looks only at the messages for its own groups.
func TestAGenuineMessageReadsLittleOfTheList(t *testing.T) {
	s, rows := newCountedSite(t, 1000)
	s.carry("local.a")
	s.fill(150)
	for i := range 150 {
		s.accept(fmt.Sprintf("<new%d@example.net>", i), fmt.Sprintf("newgroup invented.g%d", i))
	}
	checker := &gateChecker{verdict: genuine}
	s.service.PublishControlChecks(admission.ControlChecks{Checker: checker})
	for _, command := range []string{"newgroup local.b", "rmgroup local.b", "checkgroups local"} {
		checker.verdict.SignedAt = s.clock()
		rows.reset(nil)
		s.acceptControl("<"+strings.ReplaceAll(command, " ", "-")+"@example.net>", command,
			[]string{strings.TrimSuffix(signatureHeader, "\r\n")}, "local.c\tA text\r\n")
		if n := rows.count(); n > 30 {
			t.Errorf("%s read %d rows", command, n)
		}
	}
	if got := s.service.Groups().Entries(); len(got) != 1 || got[0].Name != "local.c" {
		t.Errorf("the groups are %+v", got)
	}
}

// finishes reports whether do comes to an end soon.
func finishes(do func()) bool {
	done := make(chan struct{})
	go func() {
		defer close(done)
		do()
	}()
	select {
	case <-done:
		return true
	case <-time.After(3 * time.Second):
		return false
	}
}

// After a change of the groups, gonn looks at the whole list once. Others can use the
// groups meanwhile, and change them again: then the message is judged by the groups of now.
func TestTheGroupsAreFreeWhileTheListIsRead(t *testing.T) {
	s, rows := newCountedSite(t, 201)
	s.carry("local.a")
	s.fill(200)
	s.accept("<own@example.net>", "newgroup later.a")
	reads := 0
	rows.reset(func() {
		if reads++; reads == 1 && !finishes(func() { s.carry("later.b") }) {
			t.Error("a group could not be created while the list was read")
		}
	})
	s.carry("local.b")
	// By the groups of now, the first gives way to nothing here, and an invented one goes.
	s.accept("<new@example.net>", "newgroup later.c")
	if reads != 2 {
		t.Errorf("the list was read %d times; want 2", reads)
	}
	list, err := s.service.ListControls(t.Context(), []string{"3"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, control := range list.Pending {
		ids = append(ids, control.MessageID)
	}
	if want := []string{"<own@example.net>", "<new@example.net>", "<fill0@example.net>"}; list.Count != 201 || !slices.Equal(ids, want) {
		t.Errorf("%d messages wait, the first are %q; want 201 and %q", list.Count, ids, want)
	}
}

// If the groups change again and again, the message is listed all the same.
func TestChangesOfTheGroupsDoNotHoldUpAMessageForEver(t *testing.T) {
	s, rows := newCountedSite(t, 300)
	s.fill(200)
	var changes sync.WaitGroup
	reads := 0
	rows.reset(func() {
		reads++
		done := make(chan struct{})
		changes.Go(func() {
			defer close(done)
			s.carry(fmt.Sprintf("local.g%d", reads))
		})
		select {
		case <-done:
		case <-time.After(100 * time.Millisecond): // The groups are not free this time.
		}
	})
	if !finishes(func() { s.accept("<new@example.net>", "newgroup new.a") }) {
		t.Fatal("the message is not listed")
	}
	rows.reset(nil)
	changes.Wait()
	if !strings.Contains(s.list(), "<new@example.net>") {
		t.Error("the message is not listed")
	}
}

// Messages, decisions and changes of the groups at the same time leave a list within its
// limits, in the order that a new start would find.
func TestTheListIsRightAfterManyAtOnce(t *testing.T) {
	captureLog(t)
	const limit, size = 40, 3000
	s := openReviewSite(t, t.TempDir())
	s.checkgroupsCap = size
	s.start(limit)
	s.carry("local.a")
	day := time.Unix(1740000000, 0)
	var all sync.WaitGroup
	for sender := range 4 {
		all.Go(func() {
			for i := range 40 {
				name := fmt.Sprintf("h%d.x%d", i%7, i)
				if i%3 == 0 {
					s.acceptCheckgroups(fmt.Sprintf("<c%d-%d@example.net>", sender, i), "checkgroups "+name+" h"+fmt.Sprint(sender), day, name+".a\t"+strings.Repeat("x", 60)+"\r\n")
				} else {
					s.accept(fmt.Sprintf("<n%d-%d@example.net>", sender, i), fmt.Sprintf("newgroup %s.y%d", name, sender))
				}
			}
		})
	}
	all.Go(func() {
		for i := range 21 {
			name := fmt.Sprintf("h%d.own", i%7)
			var err error
			if i/7%2 == 0 {
				_, err = s.service.SetGroup([]string{name, "false"}, true)
			} else {
				_, err = s.service.RemoveGroup([]string{name})
			}
			if err != nil {
				t.Error(err)
			}
		}
	})
	all.Wait()
	s.accept("<last@example.net>", "rmgroup local.a") // It never gives way.
	before := s.waitingText()
	bytes := 0
	list, err := s.service.ListControls(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, listed := range list.Pending {
		control, _, err := s.controls.PendingControl(t.Context(), listed.MessageID)
		if err != nil {
			t.Fatal(err)
		}
		if control.Checkgroups != nil {
			bytes += len(control.Scope)
			for _, group := range control.Checkgroups.Groups {
				bytes += len(group.Name) + len(group.Description) + 2
			}
		}
	}
	if list.Count > limit || bytes > size {
		t.Errorf("%d messages wait with %d bytes; at most %d and %d may", list.Count, bytes, limit, size)
	}
	s.start(limit)
	s.accept("<last-again@example.net>", "rmgroup local.a")
	replaced := func(text string) string {
		lines := slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool { return strings.Contains(line, "<last") })
		return strings.Join(lines, "\n")
	}
	if after := s.waitingText(); replaced(after) != replaced(before) {
		t.Errorf("after a start the list is\n%s\nand it was\n%s", after, before)
	}
}
