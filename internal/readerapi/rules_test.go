package readerapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/userdb"
)

const rulesPath = readerapi.Prefix + "rules"

// rule adds a rule of alice and returns its ID.
func (m *menuReader) rule(effect, field, value, groups string) int64 {
	m.api.t.Helper()
	return m.ruleUntil(effect, field, value, groups, "")
}

func (m *menuReader) ruleUntil(effect, field, value, groups, expires string) int64 {
	m.api.t.Helper()
	in := map[string]string{"effect": effect, "field": field, "value": value, "groups": groups}
	if expires != "" {
		in["expires"] = expires
	}
	body, err := json.Marshal(in)
	if err != nil {
		m.api.t.Fatal(err)
	}
	var added struct{ ID int64 }
	if err := json.Unmarshal([]byte(m.expect(200, "", "POST", rulesPath, string(body), m.cookie).body), &added); err != nil {
		m.api.t.Fatal(err)
	}
	return added.ID
}

// post files an article in local.talk with an author and a raw subject.
func (m *menuReader) post(id string, minute int, from, subject string, references ...string) {
	m.api.t.Helper()
	m.file(id, "local.talk", fmt.Sprintf("Wed, 16 Dec 2026 08:%02d:00 +0000", minute),
		"From: "+from+"\nSubject: "+subject+"\nReferences: "+strings.Join(references, " ")+"\n\ntext\n")
}

// expectMenu checks the outline of local.talk, the number of hidden threads
// and the hidden articles.
func (m *menuReader) expectMenu(query, outline string, hidden int, articles ...[2]int64) {
	m.api.t.Helper()
	got := m.menu("local.talk", query)
	if got.outline() != outline || got.Hidden != hidden || fmt.Sprint(got.HiddenArticles) != fmt.Sprint(articles) {
		m.api.t.Errorf("menu%s = %s, %d threads hidden, %v; want %s, %d, %v",
			query, got.outline(), got.Hidden, got.HiddenArticles, outline, hidden, articles)
	}
}

// Rules are listed, added, changed and deleted.
func TestRules(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		time.Sleep(time.Until(time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)))
		cookie := a.session()
		a.expect(200, "", "GET", rulesPath, "", cookie).isJSON(t, `{"rules":[]}`)
		a.expect(200, "", "POST", rulesPath, `{"effect":"select","field":"thread","value":" <tea@example.net>","groups":"local.talk"}`, cookie)
		a.expect(200, "", "POST", rulesPath, `{"effect":"hide","field":"subject","value":"Re: [x] make  money fast","groups":"*","expires":null}`, cookie)
		a.expect(200, "", "PUT", rulesPath+"/2", `{"effect":"hide","field":"subject","value":"AW: Make money fast","groups":"*"}`, cookie).
			isJSON(t, `{"id":2,"effect":"hide","field":"subject","value":"Make money fast","groups":"*","expires":null}`)
		for range 2 { // The answer can be lost.
			a.expect(200, "", "POST", rulesPath, example(t, "rule-request.json"), cookie).isExample(t, "rule.json")
		}
		a.expect(200, "", "GET", rulesPath, "", cookie).isExample(t, "rules.json")

		// A pattern may name groups that are hidden or unknown, and the
		// answer is the same.
		const pattern = `{"effect":"hide","field":"subject","value":"x","groups":"%s"}`
		hidden := a.expect(200, "", "PUT", rulesPath+"/1", fmt.Sprintf(pattern, "other.hidden"), cookie)
		unknown := a.expect(200, "", "PUT", rulesPath+"/1", fmt.Sprintf(pattern, "no.such"), cookie)
		if strings.Replace(hidden.body, "other.hidden", "no.such", 1) != unknown.body {
			t.Errorf("a hidden group gets %s, an unknown one %s", hidden.body, unknown.body)
		}

		for _, id := range []string{"4", "0", "-1", "x", "99999999999999999999"} {
			a.expect(404, "not_found", "PUT", rulesPath+"/"+id, example(t, "rule-request.json"), cookie)
			a.expect(404, "not_found", "DELETE", rulesPath+"/"+id, "", cookie)
		}
		a.expect(204, "", "DELETE", rulesPath+"/1", "", cookie)
		a.expect(204, "", "DELETE", rulesPath+"/2", "", cookie)
		a.expect(204, "", "DELETE", rulesPath+"/3", "", cookie)
		a.expect(200, "", "GET", rulesPath, "", cookie).isJSON(t, `{"rules":[]}`)
		a.expect(http.StatusUnauthorized, "no_session", "GET", rulesPath, "")
	})
}

// isJSON compares an answer with a text as JSON values.
func (r reply) isJSON(t *testing.T, want string) {
	t.Helper()
	if fmt.Sprint(decoded(t, r.body)) != fmt.Sprint(decoded(t, want)) {
		t.Errorf("the answer is %s; want %s", r.body, want)
	}
}

// A rule that could never match, or would match nearly everything, is a
// mistake.
func TestRefusedRules(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		cookie := a.session()
		good := map[string]string{"effect": "hide", "field": "subject", "value": "x", "groups": "*"}
		for _, change := range []string{
			"effect=", "effect=kill", "field=", "field=body", "value=", "value=Re: ",
			"groups=", "groups=local.", "groups=*.talk", "groups=!local.*", "groups=" + strings.Repeat("local.talk,", 50) + "*",
			"expires=tomorrow", "expires=1999-12-31T23:59:59Z", "expires=9999-12-31T23:59:59-12:00",
			"field=author", "field=thread", "field=author value=Max", "field=author value=" + strings.Repeat("x", 250) + "@example.net",
			"field=author value=a@example.net\tb", "field=thread value=tea@example.net", "field=thread value=<tea>", "field=thread value=<a@x><b@x>", "id=1",
		} {
			rule := make(map[string]string)
			for name, value := range good {
				rule[name] = value
			}
			for part := range strings.SplitSeq(strings.Replace(change, " value=", "\x00value=", 1), "\x00") {
				name, value, _ := strings.Cut(part, "=")
				rule[name] = value
			}
			body, err := json.Marshal(rule)
			if err != nil {
				t.Fatal(err)
			}
			a.expect(400, "bad_request", "POST", rulesPath, string(body), cookie)
		}
		a.expect(200, "", "GET", rulesPath, "", cookie).isJSON(t, `{"rules":[]}`)
	})
}

// A rule for a thread holds for the whole of it, also for what arrives
// later, when its beginning was read, and when a forged list of references
// puts an invented article above it.
func TestThreadRules(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		m.talk("<tea@x>", 1, "Tea")
		m.talk("<yes@x>", 2, "Re: Tea", "<tea@x>")
		m.talk("<other@x>", 3, "Other")
		if root := m.menu("local.talk", "").Threads[0].Root; root != "<tea@x>" {
			t.Fatalf("the root is %s", root)
		}
		id := m.rule("select", "thread", "<tea@x>", "local.talk")
		m.expectMenu("", fmt.Sprintf("1S%d .2S%[1]d | 3", id), 0)
		if why := m.menu("local.talk", "").Threads[0].Why; why.Rule != id {
			t.Errorf("the thread was selected by %v; want %d", why, id)
		}
		m.talk("<late@x>", 4, "Coffee (was: Tea)", "<tea@x>", "<yes@x>")
		m.mark(userdb.Change{Read: []userdb.Range{{First: 1, Last: 2}}})
		m.expectMenu("", fmt.Sprintf("3 | 4S%d", id), 0)
		m.talk("<forged@x>", 5, "Mine", "<invented@x>", "<tea@x>")
		if root := m.menu("local.talk", "").Threads[1].Root; root != "<invented@x>" {
			t.Fatalf("the forged root is %s", root)
		}
		m.expectMenu("", fmt.Sprintf("3 | 4S%d 5S%[1]d", id), 0)
		m.expectMenu("?all=1", fmt.Sprintf("1R .2R ..4S%d .5S%[1]d | 3", id), 0)
	})
}

// Threads that are joined by their subject match the rules for each.
func TestThreadRuleForAJoinedThread(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		m.talk("<may@x>", 1, "The FAQ")
		m.talk("<june@x>", 2, "The FAQ")
		m.rule("hide", "thread", "<june@x>", "*")
		m.expectMenu("", "", 1, [2]int64{1, 2})
	})
}

// Rules for a subject compare its base and rules for an author the address,
// both decoded and without regard to case. Each takes single articles, and
// what is left of a thread stays in order.
func TestSubjectAndAuthorRules(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		long := strings.Repeat("long ", 60)
		m.post("<1@x>", 1, "=?utf-8?Q?J=C3=BCrgen?= <Juergen@Example.net>", "=?utf-8?Q?Gr=C3=BC=C3=9Fe?=")
		m.post("<2@x>", 2, "b@example.net", "Re: Dinner", "<1@x>")
		m.post("<3@x>", 3, "juergen@example.net (J)", "Re: Dinner", "<1@x>", "<2@x>")
		m.post("<4@x>", 4, "b@example.net", "AW: =?iso-8859-1?Q?GR=DC=DFE?=", "<1@x>", "<2@x>", "<3@x>")
		m.post("<5@x>", 5, `"juergen@example.net" <c@example.net>`, "Name", "")
		m.post("<6@x>", 6, "d@example.net", "Re: "+long, "")
		m.post("<7@x>", 7, "d@example.net", "Grüße everybody", "")

		byAuthor := m.rule("hide", "author", "Jürgen <JUERGEN@example.NET>", "*")
		m.expectMenu("", "2 .4 | 5 | 6 | 7", 0, [2]int64{1, 1}, [2]int64{3, 3})
		if got := m.menu("local.talk", "").Threads[0]; got.Subject != "Re: Dinner" || !got.StartMissing || got.Older != 2 {
			t.Errorf("a thread without its hidden beginning: %+v", got)
		}
		m.expectMenu("?show=hidden", fmt.Sprintf("1H%d .2 ..3H%[1]d ...4 | 5 | 6 | 7", byAuthor), 0, [2]int64{1, 1}, [2]int64{3, 3})

		bySubject := m.rule("select", "subject", "Re: grüße", "*")
		// A menu shows a long subject cut off, with and without its "Re:".
		shown := m.menu("local.talk", "").Threads
		byLong := m.rule("hide", "subject", shown[2].Subject, "*")
		// Selecting beats hiding.
		m.expectMenu("", fmt.Sprintf("1S%d .2 ..4S%[1]d | 5 | 7", bySubject), 1, [2]int64{3, 3}, [2]int64{6, 6})
		m.expectMenu("?show=hidden", fmt.Sprintf("1S%[1]d .2 ..3H%[2]d ...4S%[1]d | 5 | 6H%[3]d | 7", bySubject, byAuthor, byLong), 1, [2]int64{3, 3}, [2]int64{6, 6})
	})
}

// What the user decided for an article counts more than any rule. What he
// has read stays read, and goes with a hidden thread.
func TestRulesAndMarks(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		for i := 1; i <= 5; i++ {
			m.talk(fmt.Sprintf("<%d@x>", i), i, "Same")
		}
		m.mark(userdb.Change{Read: []userdb.Range{{First: 1, Last: 1}},
			Selected: []userdb.Range{{First: 2, Last: 2}}, Later: []userdb.Range{{First: 3, Last: 3}}})
		hide := m.rule("hide", "subject", "Same", "*")
		m.expectMenu("", "2S 3L", 0, [2]int64{4, 5})
		m.expectMenu("?all=1", "2S 3L", 0, [2]int64{4, 5})
		m.expectMenu("?all=1&show=hidden", fmt.Sprintf("1RH%d 2S 3L 4H%[1]d 5H%[1]d", hide), 0, [2]int64{4, 5})
		selects := m.rule("select", "subject", "Same", "*")
		m.expectMenu("?all=1", fmt.Sprintf("1R 2S 3L 4S%d 5S%[1]d", selects), 0)
		for _, query := range []string{"?show=", "?show=all", "?show=hidden&show=hidden"} {
			m.expect(400, "bad_request", "GET", menuPath("local.talk", query), "", m.cookie)
		}
	})
}

// The threads stay in the order of their oldest article that is shown.
func TestHiddenArticlesDoNotOrderThreads(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		m.post("<1@x>", 1, "loud@x.example", "A")
		m.post("<2@x>", 2, "a@x.example", "B")
		m.post("<3@x>", 3, "a@x.example", "Re: A", "<1@x>")
		m.rule("hide", "author", "loud@x.example", "*")
		m.expectMenu("", "2 | 3", 0, [2]int64{1, 1})
		m.mark(userdb.Change{Read: []userdb.Range{{First: 1, Last: 1}}})
		m.expectMenu("?all=1", "2 | 3", 0)
	})
}

// Rules hold in the groups of their pattern, until they expire.
func TestRulesHaveGroupsAndAnEnd(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		m.talk("<1@x>", 1, "A")
		m.talk("<2@x>", 2, "B")
		m.talk("<3@x>", 3, "C")
		m.rule("hide", "subject", "A", "local.*,!local.talk")
		m.rule("hide", "subject", "B", "local.other,other.hidden")
		m.ruleUntil("hide", "subject", "C", "local.*", time.Now().Add(time.Hour).Format(time.RFC3339))
		m.expectMenu("", "1 | 2", 1, [2]int64{3, 3})
		time.Sleep(time.Hour)
		m.expectMenu("", "1 | 2 | 3", 0)
	})
}

// A hidden article becomes read with its group and stays hidden. Until then
// it counts as unread, and it is back when the rule goes.
func TestFinishAGroupWithHiddenThreads(t *testing.T) {
	testMenu(t, func(t *testing.T, m *menuReader) {
		m.talk("<1@x>", 1, "Loud")
		m.talk("<2@x>", 2, "Tea")
		m.talk("<3@x>", 3, "Re: Loud", "<1@x>")
		m.subscribed("local.talk")
		id := m.rule("hide", "subject", "loud", "*")
		unread := func() string { return m.expect(200, "", "GET", groupsPath, "", m.cookie).body }
		m.expectMenu("", "2", 1, [2]int64{1, 1}, [2]int64{3, 3})
		if got := unread(); !strings.Contains(got, `"unread":3`) {
			t.Errorf("with hidden articles: %s", got)
		}
		m.expect(204, "", "DELETE", fmt.Sprintf("%s/%d", rulesPath, id), "", m.cookie)
		m.expectMenu("", "1 .3 | 2", 0)
		m.rule("hide", "subject", "loud", "*")
		numbers, err := json.Marshal(m.menu("local.talk", "").HiddenArticles)
		if err != nil {
			t.Fatal(err)
		}
		m.expect(200, "", "POST", marksPath, `{"group":"local.talk","read":`+string(numbers)+`}`, m.cookie)
		m.expectMenu("", "2", 0)
		if got := unread(); !strings.Contains(got, `"unread":1`) {
			t.Errorf("after they were marked read: %s", got)
		}
	})
}

// A reply to a post of the account is selected without a rule, however the
// post was made. The account's own reply is not, nor one deeper below.
func TestRepliesToOwnPostsAreSelected(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		post := func(id, references string) {
			t.Helper()
			raw := "From: Alice <alice@example.net>\nNewsgroups: " + openGroup + "\nSubject: Tea\nMessage-ID: " + id + "\n" + references + "\ntext\n"
			if _, err := n.core.Post(t.Context(), n.identity(), readerPost(raw)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Minute)
		}
		reply := func(id, references string) {
			t.Helper()
			n.file(id, openGroup, "Subject: Re: Tea\nReferences: "+references+"\n\ntext\n")
			time.Sleep(time.Minute)
		}
		post("<mine@x.example>", "")
		reply("<his@x.example>", "<mine@x.example>")
		post("<again@x.example>", "References: <mine@x.example>\n")
		reply("<deeper@x.example>", "<mine@x.example> <his@x.example>")
		// gonn knows the poster for an hour only.
		time.Sleep(2 * ownerWindow)
		m := &menuReader{api: n.api, cookie: n.cookie}
		m.expectMenu("", "1 .2Sme ..4 .3", 0)
		id := m.rule("hide", "subject", "Tea", "*")
		m.expectMenu("", "2Sme", 0, [2]int64{1, 1}, [2]int64{3, 4})
		m.expectMenu("?show=hidden", fmt.Sprintf("1H%d .2Sme ..4H%[1]d .3H%[1]d", id), 0, [2]int64{1, 1}, [2]int64{3, 4})
	})
}

// An author the user has hidden stays hidden when he answers the user. Only
// a rule that selects brings him back.
func TestHiddenAuthorsStayHiddenInReplies(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		raw := "From: Alice <alice@example.net>\nNewsgroups: " + openGroup + "\nSubject: Tea\nMessage-ID: <mine@x.example>\n\ntext\n"
		if _, err := n.core.Post(t.Context(), n.identity(), readerPost(raw)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		n.file("<his@x.example>", openGroup, "Subject: Re: Tea\nReferences: <mine@x.example>\n\ntext\n")
		m := &menuReader{api: n.api, cookie: n.cookie}
		m.expectMenu("", "1 .2Sme", 0)
		hide := m.rule("hide", "author", "juergen@example.net", "*")
		m.expectMenu("", "1", 0, [2]int64{2, 2})
		m.expectMenu("?show=hidden", fmt.Sprintf("1 .2H%d", hide), 0, [2]int64{2, 2})
		m.rule("select", "thread", "<mine@x.example>", "*")
		if got := m.menu(openGroup, ""); len(got.HiddenArticles) != 0 {
			t.Errorf("a rule that selects the thread left %v hidden", got.HiddenArticles)
		}
	})
}

func readerPost(raw string) reader.Post {
	return reader.Post{Raw: []byte(strings.ReplaceAll(raw, "\n", "\r\n"))}
}
