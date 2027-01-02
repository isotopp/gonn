package admission_test

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/proposals"
)

// waiting is a message on the review list of the model.
type waiting struct {
	place       int // the order in which the entries came to the list
	kind, scope string
	id          string
	moderated   bool
	description string
	serial      string
	rank        int
	size        int
	yields      int
	received    time.Time
}

// modelGroup is what the model knows of a carried group.
type modelGroup struct {
	moderated   bool
	description string
}

// reviewModel has the rules of the review list in their plainest form: it looks at each
// message every time.
type reviewModel struct {
	limit, size int
	groups      map[string]modelGroup
	list        []waiting
	places      int
	applied     map[string]string // the serial by scope
}

func (m *reviewModel) holds(hierarchy string) bool {
	for name := range m.groups {
		if name == hierarchy || strings.HasPrefix(name, hierarchy+".") {
			return true
		}
	}
	return false
}

func (m *reviewModel) yields(w waiting) int {
	if w.kind == "rmgroup" || w.rank >= controlkeys.KeySwitchedOff.Rank() {
		return 0
	}
	if w.kind == "newgroup" {
		if _, carried := m.groups[w.scope]; carried {
			return 0
		}
	}
	yields := 3
	for _, name := range strings.Fields(w.scope) {
		switch {
		case name[0] == '!':
		case w.kind == "checkgroups" && m.holds(name):
			yields = min(yields, 1)
		case m.holds(proposals.Hierarchy(name)):
			yields = min(yields, 2)
		}
	}
	return yields
}

func (m *reviewModel) matters(w waiting) bool {
	group, carried := m.groups[w.scope]
	switch w.kind {
	case "checkgroups":
		return !checkgroups.OlderSerial(w.serial, m.applied[w.scope])
	case "rmgroup":
		return carried
	}
	return !carried || group.moderated != w.moderated || w.description != "" && w.description != group.description
}

func (m *reviewModel) remove(gone func(waiting) bool) { m.list = slices.DeleteFunc(m.list, gone) }

// giveWay removes the message that goes first for w, and returns its size.
func (m *reviewModel) giveWay(w waiting, candidate func(waiting) bool) (int, bool) {
	first := -1
	for i, other := range m.list {
		if other.yields > w.yields && candidate(other) && (first < 0 || other.yields > m.list[first].yields ||
			other.yields == m.list[first].yields && other.place > m.list[first].place) {
			first = i
		}
	}
	if first < 0 {
		return 0, false
	}
	size := m.list[first].size
	m.list = slices.Delete(m.list, first, first+1)
	return size, true
}

const (
	warnFull      = "pending control list full, control messages are not listed"
	warnMadeRoom  = "pending control list full, one that anybody can have made up went for a control message"
	warnSizeFull  = "pending checkgroups exceed their size cap, checkgroups are not listed"
	warnMadeSpace = "pending checkgroups exceed their size cap, one that anybody can have made up went for another"
	warnOutranked = "group control message not listed, one with a better signature waits"
)

// put lists a message, and returns the line that the log should have, if any.
func (m *reviewModel) put(w waiting) (logs string) {
	if !m.matters(w) {
		return ""
	}
	for i := range m.list {
		m.list[i].yields = m.yields(m.list[i])
	}
	w.yields = m.yields(w)
	at := slices.IndexFunc(m.list, func(other waiting) bool { return other.kind == w.kind && other.scope == w.scope })
	if slices.ContainsFunc(m.list, func(other waiting) bool { return other.id == w.id }) {
		return ""
	}
	replaces := true
	if at >= 0 {
		old := m.list[at]
		if old.rank > w.rank {
			return warnOutranked
		}
		// The messages come with rising dates.
		replaces = w.kind != "checkgroups" || w.rank > old.rank || w.serial == old.serial && w.serial == "" ||
			w.serial != "" && (old.serial == "" || checkgroups.OlderSerial(old.serial, w.serial))
	}
	before := slices.Clone(m.list)
	over := 0
	if w.kind == "checkgroups" {
		over = w.size - m.size
		for i, other := range m.list {
			if i != at {
				over += other.size
			}
		}
	}
	tooLarge := over > 0
	for over > 0 {
		size, found := m.giveWay(w, func(other waiting) bool {
			return other.size > 0 && (other.kind != w.kind || other.scope != w.scope)
		})
		if !found || !replaces {
			m.list = before
			return warnSizeFull
		}
		over -= size
	}
	if at >= 0 {
		if !replaces {
			return ""
		}
		at = slices.IndexFunc(m.list, func(other waiting) bool { return other.kind == w.kind && other.scope == w.scope })
		w.place = m.list[at].place
		m.list[at] = w
		if tooLarge {
			return warnMadeSpace
		}
		return ""
	}
	for len(m.list) >= m.limit {
		if _, found := m.giveWay(w, func(waiting) bool { return true }); !found {
			m.list = before
			if tooLarge {
				return warnSizeFull
			}
			return warnFull
		}
		logs = warnMadeRoom
	}
	m.places++
	w.place = m.places
	m.list = append(m.list, w)
	if tooLarge {
		return warnMadeSpace
	}
	return logs
}

// add carries a group. The newgroups for it that anybody can have made up go.
func (m *reviewModel) add(name string, group modelGroup) {
	if _, carried := m.groups[name]; !carried {
		m.remove(func(w waiting) bool { return w.kind == "newgroup" && w.yields > 0 && w.scope == name })
	}
	m.groups[name] = group
}

// apply makes the change of a genuine message, and returns those that it leaves without a point.
func (m *reviewModel) apply(w waiting, listed map[string]modelGroup) (overtaken []string) {
	covers := func(name string) bool { return name == w.scope }
	created := map[string]bool{}
	change := func(name string, moderated bool, description string) {
		group, carried := m.groups[name]
		created[name] = !carried
		if description == "" {
			description = group.description
		}
		m.groups[name] = modelGroup{moderated, description}
	}
	switch w.kind {
	case "newgroup":
		change(w.scope, w.moderated, w.description)
	case "rmgroup":
		delete(m.groups, w.scope)
	default:
		scope, err := checkgroups.ParseScope(w.scope)
		if err != nil {
			panic(err)
		}
		covers = scope.Contains
		for name := range m.groups {
			if _, stays := listed[name]; covers(name) && !stays {
				delete(m.groups, name)
			}
		}
		for name, group := range listed {
			change(name, group.moderated, group.description)
		}
		if w.serial != "" {
			m.applied[w.scope] = w.serial
		}
	}
	for _, other := range m.sorted() {
		lists := other.kind == "checkgroups"
		// Every message that waits is older than one that comes.
		same := lists == (w.kind == "checkgroups") && other.scope == w.scope
		if same || !lists && covers(other.scope) && !m.matters(other) || !lists && other.yields > 0 && created[other.scope] {
			overtaken = append(overtaken, other.id)
		}
	}
	m.remove(func(other waiting) bool { return slices.Contains(overtaken, other.id) })
	return overtaken
}

func (m *reviewModel) sorted() []waiting {
	return slices.SortedFunc(slices.Values(m.list), func(a, b waiting) int {
		return cmp.Or(cmp.Compare(a.yields, b.yields), a.received.Compare(b.received), cmp.Compare(a.place, b.place))
	})
}

func (m *reviewModel) text() string {
	var out strings.Builder
	for _, w := range m.sorted() {
		fmt.Fprintf(&out, "%d %s %s %s rank %d, %s\n", w.yields, w.id, w.kind, w.scope, w.rank, w.received.UTC().Format(time.DateTime))
	}
	return out.String()
}

func (s *reviewSite) waitingText() string {
	s.t.Helper()
	controls, err := s.controls.PendingControls(s.t.Context(), 0)
	if err != nil {
		s.t.Fatal(err)
	}
	var out strings.Builder
	for _, c := range controls {
		fmt.Fprintf(&out, "%d %s %s %s rank %d, %s\n", c.Yields, c.MessageID, c.Kind, c.Scope, c.Signature.Rank, c.Received.UTC().Format(time.DateTime))
	}
	return out.String()
}

// Which messages wait, which give way, their order and the lines of the log follow the
// plain rules of the model, whatever comes: messages with and without a signature,
// decisions of the operator, changes of the groups, and starts with another limit.
func TestTheReviewListKeepsItsRules(t *testing.T) {
	seen := map[string]int{}
	for seed := range uint64(3) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { followTheRules(t, rand.New(rand.NewPCG(seed, 16)), 250, seen) })
	}
	// Each rule was needed.
	for _, line := range []string{warnFull, warnMadeRoom, warnSizeFull, warnMadeSpace, warnOutranked, "no-longer-pending"} {
		if seen[line] == 0 {
			t.Errorf("never logged: %q", line)
		}
	}
}

// followTheRules takes random steps, and counts in seen what the log had.
func followTheRules(t *testing.T, random *rand.Rand, steps int, seen map[string]int) {
	logged := captureLog(t)
	const size = 500
	model := &reviewModel{limit: 12, size: size, groups: map[string]modelGroup{}, applied: map[string]string{}}
	s := openReviewSite(t, t.TempDir())
	s.checkgroupsCap = size
	checker := &gateChecker{}
	start := func() {
		s.start(model.limit)
		s.service.PublishControlChecks(admission.ControlChecks{Checker: checker})
	}
	start()

	pick := func(from ...string) string { return from[random.IntN(len(from))] }
	hierarchy := func() string {
		if random.IntN(3) == 0 {
			return fmt.Sprintf("inv%d", random.IntN(15))
		}
		return pick("comp", "comp.lang", "net", "net.x", "org")
	}
	groupName := func() string { return hierarchy() + "." + pick("a", "b", "c") }
	for step := range steps {
		// More than a minute, so that each warning is logged.
		s.advance(61 * time.Second)
		from := len(logged.String())
		did, wantLog := "", ""
		control := func() {
			w := waiting{id: fmt.Sprintf("<%d@example.net>", step), received: s.clock(), kind: pick("newgroup", "newgroup", "rmgroup", "checkgroups", "checkgroups")}
			if random.IntN(30) == 0 && len(model.list) > 0 {
				w.id = model.list[random.IntN(len(model.list))].id
			}
			listed := map[string]modelGroup{}
			text, body := "", ""
			if w.kind == "checkgroups" {
				var names []string
				for range 1 + random.IntN(3) {
					names = append(names, hierarchy())
				}
				if random.IntN(4) == 0 {
					names = append(names, "!comp.lang")
				}
				scope, err := checkgroups.ParseScope(strings.Join(names, " "))
				if err != nil {
					t.Fatal(err)
				}
				w.scope = scope.String()
				text = "checkgroups " + w.scope
				if random.IntN(2) == 0 {
					w.serial = fmt.Sprint(1 + random.IntN(12))
					text += " #" + w.serial
				}
				for range 1 + random.IntN(5) {
					name := names[0] + "." + pick("a", "b", "c", "d", "e")
					if _, twice := listed[name]; twice || !scope.Contains(name) {
						continue
					}
					description := strings.Repeat("x", 1+random.IntN(60))
					listed[name] = modelGroup{description: description}
					body += name + "\t" + description + "\r\n"
					w.size += len(name) + 1 + len(description) + 1
				}
				w.size += len(w.scope) + len(w.serial)
				if len(listed) == 0 {
					return
				}
			} else {
				w.scope = groupName()
				text = w.kind + " " + w.scope
				if w.kind == "newgroup" {
					if w.moderated = random.IntN(4) == 0; w.moderated {
						text += " moderated"
					}
					if random.IntN(3) == 0 {
						w.description = pick("One text", "Another text")
						body = "For your newsgroups file:\r\n" + w.scope + "\t" + w.description
						if w.moderated {
							body += " (Moderated)"
						}
						body += "\r\n"
					}
				}
			}
			verdict := []controlkeys.Verdict{unsigned, unsigned, unsigned, unknown, keyOff, genuine}[random.IntN(6)]
			did = fmt.Sprintf("%s %q, %s", w.id, text, verdict.State())
			w.rank = verdict.State().Rank()
			var headers []string
			if verdict.State() != controlkeys.Unsigned {
				headers = []string{strings.TrimSuffix(signatureHeader, "\r\n")}
			}
			if verdict.Genuine() {
				verdict.SignedAt = s.clock()
			}
			checker.verdict = verdict
			if !verdict.Genuine() {
				wantLog = model.put(w)
			} else if w.kind != "checkgroups" || model.matters(w) {
				if overtaken := model.apply(w, listed); len(overtaken) > 0 {
					wantLog = `no-longer-pending=` + strings.Join(overtaken, ",")
				}
			}
			s.acceptControl(w.id, text, headers, body)
		}
		review := func(w waiting, approve bool) {
			did = fmt.Sprintf("review %s, %v", w.id, approve)
			if approve && w.kind == "checkgroups" {
				if _, err := s.service.RecordAppliedCheckgroups(t.Context(), []string{w.id}); err != nil {
					t.Fatal(err)
				}
				if w.serial != "" {
					model.applied[w.scope] = w.serial
				}
			} else {
				if _, err := s.service.ReviewControl(t.Context(), []string{w.id}, approve); err != nil {
					t.Fatal(err)
				}
				if approve && w.kind == "rmgroup" {
					delete(model.groups, w.scope)
				} else if approve {
					description := w.description
					if description == "" {
						description = model.groups[w.scope].description
					}
					model.add(w.scope, modelGroup{w.moderated, description})
				}
			}
			model.remove(func(other waiting) bool { return other.id == w.id })
		}
		switch n := random.IntN(40); {
		case n < 32:
			control()
		case n < 35:
			if len(model.list) > 0 {
				review(model.list[random.IntN(len(model.list))], random.IntN(2) == 0)
			}
		case n < 38:
			name := groupName()
			did = "change " + name
			if _, carried := model.groups[name]; carried {
				if _, err := s.service.RemoveGroup([]string{name}); err != nil {
					t.Fatal(err)
				}
				delete(model.groups, name)
			} else {
				s.carry(name)
				model.add(name, modelGroup{})
			}
		case n < 39 && step%2 == 0:
			model.limit = 6 + random.IntN(10)
			did = fmt.Sprintf("start with the limit %d", model.limit)
			model.remove(func(w waiting) bool {
				_, carried := model.groups[w.scope]
				return w.kind == "newgroup" && w.yields > 0 && carried
			})
			start()
		}
		if got, want := s.waitingText(), model.text(); got != want {
			t.Fatalf("step %d, %s: on the list are\n%s\nwant\n%s", step, did, got, want)
		}
		lines := logged.String()[from:]
		for _, line := range []string{warnFull, warnMadeRoom, warnSizeFull, warnMadeSpace, warnOutranked, "no-longer-pending="} {
			if got, want := strings.Contains(lines, line), strings.HasPrefix(wantLog, line); got != want {
				t.Fatalf("step %d, %s: the log has\n%s\nwant %q", step, did, lines, wantLog)
			}
		}
		if !strings.Contains(lines, wantLog) {
			t.Fatalf("step %d, %s: the log has\n%s\nwant %q", step, did, lines, wantLog)
		}
		seen[strings.SplitN(wantLog, "=", 2)[0]]++
	}
}
