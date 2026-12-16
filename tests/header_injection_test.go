package tests

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gonn/internal/article"
	"gonn/internal/metadata"
	"gonn/internal/spool"
)

// smuggledFold tries to start Path, Xref and Control fields on continuation
// lines. Each line must stay part of the Subject field.
const smuggledFold = "Subject: Folded\r\n" +
	" Path: evil.example!not-for-mail\r\n" +
	" Xref: evil.example local.carried:1\r\n" +
	"\tControl: cancel <victim@example.net>\r\n"

const smuggledSubject = "Folded Path: evil.example!not-for-mail Xref: evil.example local.carried:1 Control: cancel <victim@example.net>"

// xref is the site's own Xref that the reader service adds on retrieval, or
// empty for a stored transit article.
func checkSmuggledFold(t *testing.T, raw []byte, path, xref string) {
	t.Helper()
	parsed, err := article.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	if got := parsed.Headers.Values("Subject"); len(got) != 1 || got[0] != smuggledSubject {
		t.Errorf("Subject = %q, want [%q]", got, smuggledSubject)
	}
	if got := parsed.Headers.Values("Path"); len(got) != 1 || got[0] != path {
		t.Errorf("Path = %q, want [%q]", got, path)
	}
	if got := parsed.Headers.Values("Xref"); xref == "" && len(got) != 0 || xref != "" && (len(got) != 1 || got[0] != xref) {
		t.Errorf("Xref = %q, want %q", got, xref)
	}
	if got := parsed.Headers.Values("Control"); len(got) != 0 {
		t.Errorf("Control = %q, want none", got)
	}
	if !strings.Contains(string(raw), smuggledFold) {
		t.Errorf("folded Subject bytes changed: %q", raw)
	}
}

// NUL and bare CR are refused by NNTP framing, other control bytes and
// blanks in names by the header parser. A blank before the colon is RFC 5322
// obsolete syntax, which RFC 5536 does not allow, and other servers may read
// "Xref : x" as Xref: it is refused for every field. Both layers give the
// command's normal rejection and keep the session in step.
var refusedHeaderFields = map[string]string{
	"nul":            "X-Note: a\x00b\r\n",
	"bare-cr":        "X-Note: a\rb\r\n",
	"control":        "X-Note: a\x01b\r\n",
	"escape":         "X-Note: a\x1b[2Jb\r\n",
	"name-8bit":      "X-\xe9: v\r\n",
	"space-in-name":  "X A: v\r\n",
	"space-colon":    "Path : evil.example!not-for-mail\r\n",
	"fold-control":   "X-Note: a\r\n \x01b\r\n",
	"fold-nul":       "X-Note: a\r\n \x00b\r\n",
	"name-control":   "X-\x01: v\r\n",
	"name-delete":    "X-\x7f: v\r\n",
	"value-delete":   "X-Note: a\x7fb\r\n",
	"name-nul":       "X\x00: v\r\n",
	"name-tab-colon": "Path\t: evil.example!not-for-mail\r\n",
	"control-colon":  "Control : cancel <victim@example.net>\r\n",
	"xref-colon":     "xReF : evil.example local.carried:1\r\n",
	"xref-tab-colon": "Xref\t: evil.example local.carried:1\r\n",
	"blanks-colon":   "X-Note \t : v\r\n",
}

func TestReaderPostHeaderBytesAndContinuationLines(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("config", "set", "path-identity", "submit.example.net")
	control("group", "add", "local.carried")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("reader", "add", "reader-fixture", "--groups", "local.*", "--password-file", secret)
	control("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("config", "set", "reader.enabled", "true")
	conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)

	proto := func(id, extra string) string {
		return "From: Reader <reader@example.net>\r\nNewsgroups: local.carried\r\nMessage-ID: " + id + "\r\n" +
			extra + "\r\nBody.\r\n"
	}
	submit := func(raw string, want int) {
		t.Helper()
		browseResponse(t, conn, read, "POST", "340")
		sendIHAVEBody(t, conn, read, raw, want)
	}

	const folded = "<folded-post@example.net>"
	submit(proto(folded, smuggledFold), 240)
	head := browseLines(t, conn, read, "HEAD "+folded, "221")
	stored := strings.Join(head, "\r\n") + "\r\n\r\nBody.\r\n"
	host := postedPathHost(t, strings.TrimPrefix(headerLine(stored, "Injection-Info"), "Injection-Info: "), "127.0.0.1")
	checkSmuggledFold(t, []byte(stored),
		"submit.example.net!.POSTED."+host+"!not-for-mail", "submit.example.net local.carried:1")

	for name, field := range refusedHeaderFields {
		id := "<refused-" + name + "@example.net>"
		submit(proto(id, "Subject: Refused\r\n"+field), 441)
		browseResponse(t, conn, read, "STAT "+id, "430")
	}
	browseResponse(t, conn, read, "STAT "+folded, "223")
}

func TestTransitHeaderBytesAndContinuationLines(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()

	now := time.Now().UTC().Truncate(time.Second)
	transit := func(id, extra string) string {
		raw := ihaveArticle(id, "local.carried", now, extra, "Body.\r\n")
		return strings.Replace(raw, "Subject: Fixture\r\n", "", 1)
	}
	const folded = "<folded-transit@example.net>"
	accepted := transit(folded, smuggledFold)
	offerArticle(t, conn, reader, folded, accepted, 235)
	refused := map[string]string{}
	for name, field := range refusedHeaderFields {
		refused["<refused-"+name+"@example.net>"] = "Subject: Refused\r\n" + field
		refused["<streamed-"+name+"@example.net>"] = "Subject: Refused\r\n" + field
	}
	// The article's only Path, written with a blank before the colon.
	const onlyPath = "<refused-only-path@example.net>"
	const streamedOnlyPath = "<streamed-only-path@example.net>"
	for id, extra := range refused {
		raw := transit(id, extra)
		if strings.HasPrefix(id, "<refused-") {
			offerArticle(t, conn, reader, id, raw, 437)
		} else {
			writeStreamingTestCommands(t, conn, streamingTestArticle(id, raw))
			expectStreamingResponse(t, reader, 439, id)
		}
	}
	for _, id := range []string{onlyPath, streamedOnlyPath} {
		raw := strings.Replace(transit(id, "Subject: Refused\r\n"), "Path: ", "Path : ", 1)
		if id == onlyPath {
			offerArticle(t, conn, reader, id, raw, 437)
		} else {
			writeStreamingTestCommands(t, conn, streamingTestArticle(id, raw))
			expectStreamingResponse(t, reader, 439, id)
		}
		refused[id] = raw
	}
	sendNNTPCommand(t, conn, reader, "QUIT", 205)
	stop()

	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	buffer, err := spool.Open(filepath.Join(site, "storage", "default.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	defer buffer.Close()
	record, err := db.Lookup(t.Context(), folded)
	if err != nil || record.Body == nil {
		t.Fatalf("folded article metadata = %+v, %v", record, err)
	}
	raw, err := buffer.Read(record.Body.Token)
	if err != nil || string(raw) != relayedArticle(accepted, defaultPathIdentity) {
		t.Fatalf("stored article = %q, %v; want the original with the site in Path %q", raw, err, accepted)
	}
	checkSmuggledFold(t, raw, "gonn!.MISMATCH.upstream!source.example!!other.example!.POSTED!not-for-mail", "")
	for id := range refused {
		// History may have the Message-ID, but not an article.
		if entry, err := db.Lookup(t.Context(), id); err != nil && !errors.Is(err, metadata.ErrUnknown) || entry.Body != nil {
			t.Errorf("refused %s was stored: %+v, %v", id, entry, err)
		}
	}
}
