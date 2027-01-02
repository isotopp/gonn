package spamfilter

import (
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"mime/quotedprintable"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
)

var noon = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// words is a text that is long enough to count.
const words = "Buy these wonderful watches today, they are cheaper than anywhere else!\r\n"

// post is an article for the checks that count.
type post struct {
	from, subject, headers, body string
	path                         string
	// date is when it was posted, and arrived when it came. If only one is set,
	// the other is the same.
	date, arrived time.Time
}

func (p post) article(t testing.TB) Article {
	t.Helper()
	orElse := func(value *string, other string) {
		if *value == "" {
			*value = other
		}
	}
	orElse(&p.from, "Poster <poster@example.net>")
	orElse(&p.subject, "Test")
	orElse(&p.path, "peer.example!news.example!not-for-mail")
	if p.date.IsZero() {
		p.date = p.arrived
	}
	if p.arrived.IsZero() {
		p.arrived = p.date
	}
	raw := "Path: " + p.path + "\r\nFrom: " + p.from + "\r\nNewsgroups: local.test\r\nSubject: " + p.subject +
		"\r\nMessage-ID: <1@example.net>\r\nDate: " + p.date.UTC().Format(time.RFC1123Z) + "\r\n" + p.headers + "\r\n" + p.body
	parsed, err := article.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("%v in %q", err, raw)
	}
	return Article{Parsed: parsed, Raw: []byte(raw), Arrived: p.arrived}
}

// only are the settings with one check, which drops.
func only(check Check) Settings {
	settings := countless()
	settings.Crosspost, settings.Binary = Off, Off
	*map[Check]*Mode{Body: &settings.Body, Sender: &settings.Sender, Host: &settings.Host}[check] = Drop
	return settings
}

// send checks a post, and returns the count of its hit, or 0.
func (f *Filter) send(t testing.TB, p post) int {
	t.Helper()
	verdict := f.Check(p.article(t))
	if len(verdict.Hits) == 0 {
		return 0
	}
	return verdict.Hits[0].Count
}

const account = "Injection-Info: news.example; posting-account=\"joe\"; posting-host=\"192.0.2.1\"\r\n"

// A flood is a hit from the first article above the limit on, for as long as it
// runs, and once more after it was quiet.
func TestFloods(t *testing.T) {
	for _, c := range []struct {
		check Check
		post  post
		limit int
		quiet time.Duration
	}{
		{Body, post{body: words}, 5, 2 * time.Hour},
		{Body, post{body: words, headers: "References: <0@example.net>\r\n"}, 10, 2 * time.Hour},
		{Sender, post{body: "short\r\n"}, 20, 30 * time.Minute},
		{Host, post{body: "short\r\n", headers: account}, 20, time.Hour},
	} {
		f := New(only(c.check))
		c.post.date = noon
		for i := range 100 {
			want := 0
			if i >= c.limit {
				want = i + 1
			}
			if got := f.send(t, c.post); got != want {
				t.Fatalf("%s: article %d has the count %d; want %d", c.check, i+1, got, want)
			}
			c.post.date = c.post.date.Add(c.quiet)
		}
		c.post.date = c.post.date.Add(time.Second)
		if got := f.send(t, c.post); got != 0 {
			t.Errorf("%s: a count of %d after the quiet time", c.check, got)
		}
	}
}

// Ordinary traffic has no hits: each article differs in what the check compares.
func TestOrdinaryTraffic(t *testing.T) {
	f := New(DefaultSettings())
	for i := range 200 {
		p := post{
			from: fmt.Sprintf("P <p%d@example.net>", i%40), subject: fmt.Sprintf("Re: thread %d on something", i%50),
			headers: fmt.Sprintf("Injection-Info: news.example; posting-host=\"192.0.2.%d\"\r\n", i%40),
			body:    fmt.Sprintf("Answer number %d, which says something of its own about it.\r\n", i) + strings.Repeat("\r\n", i%7),
			date:    noon.Add(time.Duration(i) * time.Minute),
		}
		if got := f.Check(p.article(t)); len(got.Hits) != 0 {
			t.Fatalf("article %d: %+v", i, got.Hits)
		}
	}
	// "Thanks" is too short to tell.
	for i := range 50 {
		p := post{from: fmt.Sprintf("p%d@example.net", i), body: "> " + words + "\r\nThanks\r\n", date: noon}
		if got := f.Check(p.article(t)); len(got.Hits) != 0 {
			t.Fatalf("thanks %d: %+v", i, got.Hits)
		}
	}
}

func TestEqualTexts(t *testing.T) {
	const thai = "สวัสดีชาวโลก นี่คือข้อความที่ยาวพอสำหรับการนับจำนวนตัวอักษรของตัวกรองนี้"
	const russian = "Покупайте наши замечательные часы, дешевле вы нигде не найдёте!"
	qp := func(text string) string {
		var out strings.Builder
		w := quotedprintable.NewWriter(&out)
		_, _ = w.Write([]byte(text))
		_ = w.Close()
		return out.String()
	}
	koi8 := func(text string) string {
		const letters = "юабцдефгхийклмнопярстужвьызшэщчъЮАБЦДЕФГХИЙКЛМНОПЯРСТУЖВЬЫЗШЭЩЧЪ"
		var out strings.Builder
		for _, r := range text {
			switch i := strings.IndexRune(letters, r); {
			case r == 'ё':
				out.WriteByte(0xA3)
			case i >= 0:
				out.WriteByte(byte(0xC0 + i/2))
			default:
				out.WriteRune(r)
			}
		}
		return out.String()
	}
	const base64Text = "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n"
	const quotedText = "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n"
	const forms = "Content-Type: multipart/alternative; boundary=b\r\n"
	inForms := func(plain, html string) string {
		return multipart("\r\n"+plain, "Content-Type: text/html\r\n\r\n<p>"+html+"</p>")
	}
	encoded := func(text string) string { return inLines(base64.StdEncoding.EncodeToString([]byte(text)), 76) }
	for name, c := range map[string]struct {
		a, b post
		same bool
	}{
		"case, spaces and punctuation": {post{body: words}, post{body: "BUY  THESE\r\nwonderful-watches (today) they are cheaper than anywhere else"}, true},
		"quoted lines":                 {post{body: words}, post{body: "> said before\r\n >> and before\r\n" + words}, true},
		"another word":                 {post{body: words}, post{body: strings.Replace(words, "watches", "clocks", 1)}, false},
		"another digit":                {post{body: words + "1"}, post{body: words + "2"}, false},
		"base64":                       {post{body: words}, post{headers: base64Text, body: encoded(words)}, true},
		"quoted-printable":             {post{body: words}, post{headers: quotedText, body: "=42uy these wonderful watches today, they are cheaper =\r\nthan anywhere else"}, true},
		"Thai":                         {post{body: thai}, post{headers: base64Text, body: encoded("*" + thai + "*")}, true},
		"Thai, another":                {post{body: thai}, post{body: strings.Replace(thai, "ชาวโลก", "ทุกคน", 1)}, false},
		"Cyrillic":                     {post{body: russian}, post{headers: "Content-Type: text/plain; charset=koi8-r\r\n", body: koi8(strings.ToUpper(russian[:2]) + russian[2:])}, true},
		"Cyrillic, quoted-printable":   {post{body: strings.ToUpper(russian)}, post{headers: quotedText, body: qp(russian)}, true},
		"HTML":                         {post{body: words}, post{headers: "Content-Type: text/html\r\n", body: "<p>Buy these <b>wonderful</b> watches today, they are cheaper than anywhere else!</p>"}, true},
		"HTML behind a short text":     {post{headers: forms, body: inForms("Hello", words)}, post{headers: forms, body: inForms("Hello.", "<b>"+words+"</b>")}, true},
		"HTML, another":                {post{headers: forms, body: inForms("Hello", words)}, post{headers: forms, body: inForms("Hello", words+"1")}, false},
		"HTML behind a long text":      {post{body: words}, post{headers: forms, body: inForms(words, "<b>"+words+"</b> and more")}, true},
		"Greek sigma":                  {post{body: strings.Repeat("ΟΔΟΣ ", 12)}, post{body: strings.Repeat("οδος ", 12)}, true},
	} {
		settings := only(Body)
		settings.BodyLimit = 1
		f := New(settings)
		c.a.date, c.b.date = noon, noon
		f.send(t, c.a)
		if got := f.send(t, c.b); got != 2 == c.same {
			t.Errorf("%s: the count is %d; want the same text: %t", name, got, c.same)
		}
	}
}

func TestShortTexts(t *testing.T) {
	settings := only(Body)
	settings.BodyLimit = 1
	f := New(settings)
	for text, want := range map[string]int{strings.Repeat("ab ", 19) + "a.": 0, strings.Repeat("ab ", 20): 2, strings.Repeat("ส ", 40): 2} {
		f.send(t, post{body: text, date: noon})
		if got := f.send(t, post{body: text, date: noon}); got != want {
			t.Errorf("%q: %d; want %d", text, got, want)
		}
	}
}

func TestEqualSenders(t *testing.T) {
	first := post{from: "Joe <joe@example.net>", subject: "Cheap watches 17", body: "one\r\ntwo\r\n"}
	for name, c := range map[string]struct {
		other post
		same  bool
	}{
		"another number":  {post{from: first.from, subject: "Cheap watches 1234 5", body: "1\r\n2\r\n"}, true},
		"encoded":         {post{from: `"J." <JOE@example.net>`, subject: "=?utf-8?B?Q2hlYXAgd2F0Y2hlcyA5?=", body: "1\r\n2\r\n"}, true},
		"another subject": {post{from: first.from, subject: "Cheap 17 watches", body: first.body}, false},
		"another sender":  {post{from: "Joe <jim@example.net>", subject: first.subject, body: first.body}, false},
		"another length":  {post{from: first.from, subject: first.subject, body: first.body + "\r\n"}, false},
	} {
		settings := only(Sender)
		settings.SenderLimit = 1
		f := New(settings)
		first.date, c.other.date = noon, noon
		f.send(t, first)
		if got := f.send(t, c.other); got != 2 == c.same {
			t.Errorf("%s: the count is %d; want the same: %t", name, got, c.same)
		}
	}
}

func TestAuthor(t *testing.T) {
	const path = "peer.example!news.example!not-for-mail"
	for _, c := range []struct{ headers, site, name string }{
		{account, "news.example", "account joe"},
		{"Injection-Info: News.Example;\r\n\tposting-host=\"Home.example:192.0.2.1\";\r\n\tmail-complaints-to=\"a@b.example\"\r\n", "news.example", "host home.example:192.0.2.1"},
		{"Injection-Info: news.example; Posting-Host=192.0.2.1 (joe; posting-account=x)\r\n", "news.example", "host 192.0.2.1"},
		{"Injection-Info: news.example; posting-host=\"2001:db8::1\"\r\n", "news.example", "host 2001:db8::1"},
		{"Injection-Info: news.example; posting-account=\"a;b\\\"c\"; posting-account=\"other\"\r\n", "news.example", "account a;b\"c"},
		{"Injection-Info: news.example; posting-account=\" \"; posting-host=\"192.0.2.1\"\r\n", "news.example", "host 192.0.2.1"},
		// A site that names itself, or nobody.
		{"Injection-Info: news.example; posting-host=\"NEWS.example:192.0.2.9\"\r\n", "news.example", ""},
		{"Injection-Info: news.example; posting-host=\"localhost:127.0.0.1\"\r\n", "news.example", ""},
		{"Injection-Info: news.example; posting-host=\"::1\"\r\n", "news.example", ""},
		{"Injection-Info: news.example; logging-data=\"1\"\r\nNNTP-Posting-Host: 192.0.2.1\r\n", "news.example", ""},
		{"Injection-Info: news.example\r\n", "news.example", ""},
		{"Injection-Info: ; posting-host=\"192.0.2.1\"\r\n", "", ""},
		{"Injection-Info: news.example; posting-host=\"unclosed", "news.example", "host unclosed"},
		{"Injection-Info: news.example; posting-host\r\n", "news.example", ""},
		// Old servers.
		{"NNTP-Posting-Host: 192.0.2.1\r\n", "news.example", "host 192.0.2.1"},
		{"NNTP-Posting-Host: news.example\r\n", "news.example", ""},
		{"", "news.example", ""},
	} {
		if !strings.HasSuffix(c.headers, "\r\n") && c.headers != "" {
			c.headers += "\r\n"
		}
		s := subject{Article: post{headers: c.headers, path: path, date: noon}.article(t)}
		if site, name := s.author(); site != c.site || name != c.name {
			t.Errorf("%q: %q at %q; want %q at %q", c.headers, name, site, c.name, c.site)
		}
	}
	// Whatever a site writes costs little.
	hostile := "Injection-Info: news.example" + strings.Repeat("; posting-host=(", 20_000) + "\r\n"
	s := subject{Article: post{headers: hostile, date: noon}.article(t)}
	if _, name := s.author(); name != "" {
		t.Errorf("a name of %d bytes", len(name))
	}
}

// The same name at two sites is two authors.
func TestAuthorsOfTwoSites(t *testing.T) {
	settings := only(Host)
	settings.HostLimit = 1
	f := New(settings)
	for _, site := range []string{"a.example", "b.example", "c.example"} {
		if got := f.send(t, post{headers: "Injection-Info: " + site + "; posting-account=joe\r\n", date: noon}); got != 0 {
			t.Errorf("%s: %d", site, got)
		}
	}
}

func TestControlMessagesDoNotCount(t *testing.T) {
	f := New(DefaultSettings())
	for range 50 {
		if got := f.send(t, post{headers: "Control: cancel <0@example.net>\r\n" + account, body: words, date: noon}); got != 0 {
			t.Fatalf("a count of %d", got)
		}
	}
	for _, table := range f.Tables() {
		if table.Keys != 0 {
			t.Errorf("%+v", table)
		}
	}
}

// A peer delivers 30 days of a busy server within a minute: one author who posts
// each hour, and a program that posts a list every 40 minutes. Meanwhile their
// articles of today come from another peer.
func TestBacklog(t *testing.T) {
	for name, order := range map[string]func(n int) []int{
		"oldest first": func(n int) []int {
			order := make([]int, n)
			for i := range order {
				order[i] = i
			}
			return order
		},
		"newest first": func(n int) []int {
			order := make([]int, n)
			for i := range order {
				order[i] = n - 1 - i
			}
			return order
		},
		"shuffled": rand.New(rand.NewPCG(1, 2)).Perm,
	} {
		settings := DefaultSettings()
		settings.Body = Off // It goes by the arrival.
		f := New(settings)
		check := func(p post) {
			if got := f.Check(p.article(t)); len(got.Hits) != 0 {
				t.Fatalf("%s: %s: %+v", name, p.date, got.Hits)
			}
		}
		for i, at := range order(30 * 24) {
			arrived := noon.Add(time.Duration(i) * 50 * time.Millisecond)
			date := noon.Add(-time.Duration(30*24-at) * time.Hour)
			check(post{from: "joe@example.net", subject: "Re: x", headers: account, body: "one\r\n", date: date.Add(time.Duration(at%7) * time.Minute), arrived: arrived})
			check(post{from: "bot@example.net", subject: fmt.Sprintf("List %d", at), body: "one\r\n", date: date.Add(time.Duration(at%2) * time.Minute), arrived: arrived})
			if i%90 == 0 {
				check(post{from: "joe@example.net", subject: "Re: x", headers: account, body: "one\r\n", date: arrived, arrived: arrived})
			}
		}
	}
}

// A flood is found in any order, also if it is old, while articles of today with
// the same key come in between.
func TestFloodsOutOfOrder(t *testing.T) {
	for _, check := range []Check{Sender, Host} {
		f := New(only(check))
		hits := 0
		for i, at := range rand.New(rand.NewPCG(3, 4)).Perm(200) {
			arrived := noon.Add(time.Duration(i) * time.Second)
			if f.send(t, post{headers: account, date: noon.Add(-72*time.Hour + time.Duration(at)*time.Minute), arrived: arrived}) > 0 {
				hits++
			}
			if i%20 == 0 && f.send(t, post{headers: account, date: arrived}) > 0 {
				t.Errorf("%s: an article of today is a hit", check)
			}
		}
		// The first articles may look like two or more runs until others join them.
		if hits < 160 {
			t.Errorf("%s: %d hits of 200", check, hits)
		}
	}
}

// An article that is taken back leaves the count and the table as they were.
func TestUndoOfCounts(t *testing.T) {
	f := New(DefaultSettings())
	flood := post{headers: account, body: words, date: noon}.article(t)
	for range 100 { // Deferred each time.
		verdict := f.Check(flood)
		if len(verdict.Hits) != 0 {
			t.Fatalf("%+v", verdict.Hits)
		}
		f.Undo(verdict)
	}
	for _, table := range f.Tables() {
		if table.Keys != 0 {
			t.Errorf("%+v", table)
		}
	}
	for range 5 {
		f.Check(flood)
	}
	f.Undo(f.Check(flood))
	if got := f.Check(flood); len(got.Hits) != 1 || got.Hits[0].Count != 6 {
		t.Errorf("%+v", got.Hits)
	}
}

func TestConcurrentChecks(t *testing.T) {
	store := &memoryStore{}
	f, err := Open(t.Context(), DefaultSettings(), store, noon)
	if err != nil {
		t.Fatal(err)
	}
	flood := post{headers: account, body: words, date: noon}.article(t)
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			for i := range 200 {
				verdict := f.Check(flood)
				if i%2 == 0 {
					f.Undo(verdict)
				}
			}
		})
	}
	wait.Go(func() {
		for range 20 {
			if err := f.Save(t.Context(), noon); err != nil {
				t.Error(err)
			}
			f.Tables()
		}
	})
	wait.Wait()
	if got := f.Check(flood); len(got.Hits) != 3 || got.Hits[0].Count != 801 {
		t.Errorf("%+v", got.Hits)
	}
}

func BenchmarkCheckOrdinary(b *testing.B) {
	line := "An ordinary line of text, as people write them in a newsgroup.\r\n"
	f := New(DefaultSettings())
	articles := make([]Article, 1<<14)
	for i := range articles {
		articles[i] = post{
			from: fmt.Sprintf("Poster <p%d@example.net>", i), subject: fmt.Sprintf("Re: a question about %d things", i),
			headers: fmt.Sprintf("Injection-Info: news.example; posting-host=\"192.0.2.1\"; posting-account=\"a%d\"; mail-complaints-to=\"abuse@news.example\"\r\n", i) +
				"References: <0@example.net>\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n",
			body: fmt.Sprintf("%d\r\n", i) + strings.Repeat(line, 31), date: noon,
		}.article(b)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for i := rand.IntN(len(articles)); pb.Next(); i++ {
			f.Check(articles[i%len(articles)])
		}
	})
}

// The text around a binary counts, whether or not the check binary is on, and the
// binary itself does not.
func TestTextAroundBinaries(t *testing.T) {
	uu := func(i, lines int) string {
		data := uuLines(lines + i)
		return "begin 644 a" + fmt.Sprint(i) + ".bin\r\n" + data[len(data)-lines*63:] + "`\r\nend\r\n"
	}
	yEnc := func(i, lines int) string {
		data := fmt.Sprintf("=ybegin part=%d line=128 size=1000000 name=a.bin\r\n=ypart begin=1 end=2\r\n", i)
		for line := range lines {
			data += strings.Repeat(string(rune('!'+i)), 128+line%2) + "\r\n"
		}
		return data + "Q" + fmt.Sprint(i) + "\r\n=yend size=1000\r\n"
	}
	base64 := func(i, lines int) string { return base64Lines(noise(lines*57 + i)[i:], lines) }
	const spam = "Buy these wonderful watches today,\r\n" // With after, 40 letters and more.
	const after = "they are cheaper than anywhere else!\r\n"
	const mixed = "Content-Type: multipart/mixed; boundary=b\r\n"
	for name, c := range map[string]struct {
		headers string
		body    func(i int) string
		text    bool // It counts in a group that is for texts.
		files   bool // It counts in a group that takes binaries.
	}{
		"small uuencode":         {"", func(i int) string { return spam + uu(i, 4) + after }, true, true},
		"small yEnc":             {"", func(i int) string { return spam + yEnc(i, 3) + after }, true, true},
		"yEnc without an end":    {"", func(i int) string { return strings.Split(yEnc(i, 3), "Q")[0] + spam + after }, true, true},
		"later part of uuencode": {"", func(i int) string { return spam + strings.SplitAfterN(uu(i, 12), "\r\n", 2)[1] + after }, true, true},
		"large uuencode":         {"", func(i int) string { return spam + uu(i, 200) + after }, true, false},
		"large yEnc":             {"", func(i int) string { return spam + yEnc(i, 200) + after }, true, false},
		"large base64":           {"", func(i int) string { return spam + after + base64(i, 200) }, true, false},
		"attached": {mixed, func(i int) string {
			return multipart("\r\n"+spam+after, "Content-Type: image/png\r\nContent-Transfer-Encoding: base64\r\n\r\n"+base64(i, 200))
		}, true, false},
		"yEnc in a part":         {mixed, func(i int) string { return multipart("\r\n"+spam+yEnc(i, 3)+after, "\r\nmore") }, true, true},
		"8-bit text":             {"", func(i int) string { return spam + "Gr\xfc\xdfe\r\n" + uu(i, 4) + after }, true, true},
		"nothing but a binary":   {"", func(i int) string { return uu(i, 200) }, false, false},
		"a short line, uuencode": {"", func(i int) string { return "holidays.rar of 2026, greetings\r\n" + uu(i, 200) }, false, false},
		"a short line, yEnc":     {"", func(i int) string { return "holidays.rar of 2026, greetings\r\n" + yEnc(i, 200) }, false, false},
		"a line with the number": {"", func(i int) string {
			return fmt.Sprintf("Part %d of 80 of holidays-in-the-mountains-2026.rar, enjoy\r\n", i) + yEnc(i, 200)
		}, false, false},
		"another text each time": {"", func(i int) string { return spam + after + fmt.Sprint(i) + "\r\n" + uu(i, 4) }, false, false},
	} {
		for _, group := range []struct {
			pattern string
			want    bool
		}{{"", c.text}, {"local.*", c.files}} {
			settings := only(Body)
			settings.BinaryGroups = group.pattern
			f := New(settings)
			hits := 0
			for i := range 8 {
				if f.send(t, post{headers: c.headers, body: c.body(i), date: noon}) > 0 {
					hits++
				}
			}
			if want := map[bool]int{true: 3}[group.want]; hits != want {
				t.Errorf("%s, groups for binaries %q: %d hits; want %d", name, group.pattern, hits, want)
			}
		}
	}
}

// Of a long text, the beginning and the length tell.
func TestLongTexts(t *testing.T) {
	long := strings.Repeat("Привет, some words. ", 2000)
	const latin1 = "Content-Type: text/plain; charset=iso-8859-1\r\n"
	for name, c := range map[string]struct {
		a, b post
		same bool
	}{
		"the same":             {post{body: long}, post{body: long}, true},
		"the same, decoded":    {post{body: long, headers: latin1}, post{body: long, headers: latin1}, true},
		"another length":       {post{body: long}, post{body: long + "more"}, false},
		"another beginning":    {post{body: long}, post{body: "x" + long[:len(long)-1]}, false},
		"another far behind":   {post{body: long + "a"}, post{body: long + "b"}, true},
		"only as far as read":  {post{body: long}, post{body: long[:maxCompared]}, false},
		"shorter than the cut": {post{body: long[:maxCompared-1] + "a"}, post{body: long[:maxCompared-1] + "b"}, false},
	} {
		settings := only(Body)
		settings.BodyLimit = 1
		f := New(settings)
		c.a.date, c.b.date = noon, noon
		f.send(t, c.a)
		if got := f.send(t, c.b); got != 2 == c.same {
			t.Errorf("%s: the count is %d; want the same: %t", name, got, c.same)
		}
	}
}

// Where the beginning of a long body has no text to compare, the beginning itself
// and the length tell.
func TestLongBodiesThatBeginWithoutText(t *testing.T) {
	const mixed = "MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=b\r\n"
	const html = "MIME-Version: 1.0\r\nContent-Type: text/html\r\n"
	const attached = "Content-Type: %s\r\nContent-Disposition: attachment; filename=a\r\nContent-Transfer-Encoding: %s\r\n\r\n%s"
	style := strings.Repeat("p { margin: 0 }\r\n", 600)
	quoted := strings.Repeat("> This line is from the article that all of them answer.\r\n", 200)
	picture := func(i, lines int) string { return base64Lines(noise(lines*57 + i)[i:], lines) }
	for name, c := range map[string]struct {
		headers string
		body    func(i int) string
		groups  string // Those that take binaries.
		counts  bool
	}{
		"behind an attached text": {mixed, func(int) string {
			return multipart(fmt.Sprintf(attached, "text/plain", "7bit", style), "\r\n"+words)
		}, "", true},
		"behind an attached picture": {mixed, func(int) string {
			return multipart(fmt.Sprintf(attached, "image/png", "base64", picture(0, 200)), "\r\n"+words)
		}, "", true},
		"behind a comment": {html, func(int) string { return "<!-- " + style + " --><p>" + words + "</p>" }, "", true},
		"behind a style":   {html, func(int) string { return "<style>" + style + "</style><p>" + words + "</p>" }, "", true},
		"behind blanks":    {"", func(int) string { return strings.Repeat("\r\n", 5000) + words }, "", true},

		"another length": {html, func(i int) string { return "<style>" + style + "</style>" + strings.Repeat("a", i) }, "", false},
		"another picture": {mixed, func(i int) string {
			return multipart("\r\nLook", fmt.Sprintf(attached, "image/png", "base64", picture(i, 120)))
		}, "", false},
		"a short text, the same picture": {mixed, func(i int) string {
			return multipart(fmt.Sprintf("\r\nLook, %d", i), fmt.Sprintf(attached, "image/png", "base64", picture(0, 120)))
		}, "", false},
		"short answers below a long quotation": {"", func(int) string { return quoted + "Thanks\r\n" }, "", false},
		"the same in Cyrillic, quoted-printable": {"Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n", func(int) string {
			return strings.Repeat("> "+strings.Repeat("=D0=96", 11)+"=\r\n"+strings.Repeat("=D0=96", 12)+"\r\n", 80) + "=D0=94=D0=B0\r\n"
		}, "", false},
		"a group for binaries": {mixed, func(int) string {
			return multipart(fmt.Sprintf(attached, "image/png", "base64", picture(0, 120)))
		}, "local.*", false},
		"a short body": {html, func(int) string { return "<style>" + style[:5000] + "</style>Hello" }, "", false},
	} {
		settings := only(Body)
		settings.BinaryGroups = c.groups
		f := New(settings)
		hits := 0
		for i := range 8 {
			// Mail programs make a new boundary for each article.
			own := fmt.Sprintf("b%d", i)
			headers := strings.Replace(c.headers, "boundary=b", "boundary="+own, 1)
			body := strings.ReplaceAll(c.body(i), "--b", "--"+own)
			if f.send(t, post{headers: headers, body: body, date: noon}) > 0 {
				hits++
			}
		}
		if want := map[bool]int{true: 3}[c.counts]; hits != want {
			t.Errorf("%s: %d hits; want %d", name, hits, want)
		}
	}
}
