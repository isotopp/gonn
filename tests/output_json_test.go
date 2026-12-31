package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// goldenOutput compares got with testdata/name, or rewrites the file with
// -update. The files were written by the binary before the stats and peer
// commands carried structured data, so they pin the text form.
func goldenOutput(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("gonn output differs from %s:\ngot:\n%s\nwant:\n%s", path, got, want)
	}
}

// volatileStats names the stats lines whose values change from run to run:
// listener ports, the uptime, the end of the certificate, latencies, sync counts and times, and the
// reference count, which the counting pass fills in later. The article store's
// size and writes depend on how its log is laid out.
var volatileStats = regexp.MustCompile(`(?m)^(NNTP (?:implicit TLS|STARTTLS)|management HTTPS|metrics HTTP|uptime|certificate ends|.* p50|.* p99|.* syncs|.* sync time|sync rounds|filing busy|filing batches|filing batch items|article store .*|storage free bytes|storage .*articles): .*$`)

// maskStats replaces the values of the volatile stats lines with "*".
func maskStats(stats string) string {
	return volatileStats.ReplaceAllString(stats, "$1: *")
}

// outputSite is a running site with an inbound peer, an outbound peer
// whose feed is paused, and a peer with both directions; two carried
// groups, one moderated; and two readers, one disabled.
func outputSite(t *testing.T) (binary, site string) {
	t.Helper()
	binary = buildControlTestBinary(t)
	site = shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"peer", "inbound", "set", "up", "up-login"},
		{"peer", "outbound", "set", "down", "news.example.org:563", "down-login"},
		{"peer", "inbound", "set", "both", "both-in"},
		{"peer", "outbound", "set", "both", "news.example.net:563", "both-out", "--path-identity", "News.Example.NET", "--path-identity", "old.example.net"},
	} {
		controlTestCommand(t, binary, site, true, append(args, "--password-file", secret)...)
	}
	controlTestCommand(t, binary, site, true, "peer", "pause", "both", "inbound")
	for _, args := range [][]string{
		{"group", "add", "local.test"},
		{"group", "add", "local.review", "--moderated"},
		{"reader", "add", "bob", "--groups", "local.*,!local.review", "--password-file", secret},
		{"reader", "add", "alice", "--password-file", secret},
		{"reader", "disable", "bob"},
	} {
		controlTestCommand(t, binary, site, true, args...)
	}
	return binary, site
}

// The text form of the commands with JSON output is the same as before
// they had it (US-09), except that group list now shows the submission
// form, peer status the agreed connections and the spam filter, and stats the web
// newsreader, the spam filter and the bytes of each metabuf.
// Readers are listed without their verifiers.
func TestTextOutputIsUnchanged(t *testing.T) {
	t.Parallel()
	binary, site := outputSite(t)
	goldenOutput(t, "peer-list.txt", controlTestCommand(t, binary, site, true, "peer", "list"))
	goldenOutput(t, "peer-status-both.txt", controlTestCommand(t, binary, site, true, "peer", "status", "both"))
	goldenOutput(t, "peer-status-up.txt", controlTestCommand(t, binary, site, true, "peer", "status", "up"))
	goldenOutput(t, "buffer-list.txt", controlTestCommand(t, binary, site, true, "storage", "buffer", "list"))
	goldenOutput(t, "buffer-list-default.txt", controlTestCommand(t, binary, site, true, "storage", "buffer", "list", "default"))
	goldenOutput(t, "reader-list.txt", controlTestCommand(t, binary, site, true, "reader", "list"))
	goldenOutput(t, "group-list.txt", controlTestCommand(t, binary, site, true, "group", "list"))
	stats := controlTestCommand(t, binary, site, true, "stats")
	if !strings.HasPrefix(stats, "gonn is running\n") {
		t.Fatalf("stats = %q", stats)
	}
	goldenOutput(t, "stats.txt", maskStats(stats))
}

// decodeOne decodes output as exactly one JSON document into v.
func decodeOne(t *testing.T, output string, v any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(output))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("decode %T: %v\n%s", v, err, output)
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		t.Fatalf("output holds more than one JSON document: %v\n%s", err, output)
	}
}

type subscriptionJSON struct {
	Allowed   string `json:"allowed"`
	Requested string `json:"requested"`
	Effective struct {
		Allowed   string `json:"allowed"`
		Requested string `json:"requested"`
	} `json:"effective"`
}

type peerDirectionsJSON struct {
	Name    string `json:"name"`
	Legacy  bool   `json:"legacy"`
	Inbound *struct {
		Username    string `json:"username"`
		Paused      bool   `json:"paused"`
		HasPassword bool   `json:"has_password"`
	} `json:"inbound"`
	Outbound *struct {
		Address     string `json:"address"`
		Username    string `json:"username"`
		Paused      bool   `json:"paused"`
		Connections int    `json:"connections"`
		HasPassword bool   `json:"has_password"`
		TLSMode     string `json:"tls_mode"`
		QueueWindow int    `json:"queue_window_seconds"`
	} `json:"outbound"`
	PathIdentities  []string         `json:"path_identities"`
	SpamReportOnly  bool             `json:"spam_report_only"`
	Subscription    subscriptionJSON `json:"subscription"`
	ManagementUsers []string         `json:"management_users"`
}

// stats --output json, peer list --output json and peer status --output
// json print one JSON document each that describes the site (US-09).
func TestJSONOutput(t *testing.T) {
	t.Parallel()
	binary, site := outputSite(t)

	var list struct {
		Peers []peerDirectionsJSON `json:"peers"`
	}
	decodeOne(t, controlTestCommand(t, binary, site, true, "peer", "list", "--output", "json"), &list)
	const rest = `,"spam_report_only":false,"subscription":{"allowed":"","requested":"","effective":{"allowed":"","requested":""}},"management_users":[]`
	want := `{"peers":[` +
		`{"name":"both","legacy":false,"inbound":{"username":"both-in","paused":true,"has_password":true},"outbound":{"address":"news.example.net:563","username":"both-out","paused":false,"connections":4,"has_password":true,"tls_mode":"implicit","queue_window_seconds":604800},` +
		`"path_identities":["news.example.net","old.example.net"]` + rest + `},` +
		`{"name":"down","legacy":false,"inbound":null,"outbound":{"address":"news.example.org:563","username":"down-login","paused":false,"connections":4,"has_password":true,"tls_mode":"implicit","queue_window_seconds":604800},"path_identities":["down"]` + rest + `},` +
		`{"name":"up","legacy":false,"inbound":{"username":"up-login","paused":false,"has_password":true},"outbound":null,"path_identities":["up"]` + rest + `}]}`
	if got, _ := json.Marshal(list); string(got) != want {
		t.Errorf("peer list JSON = %s\nwant %s", got, want)
	}

	var status struct {
		peerDirectionsJSON
		Waiting  int64 `json:"outbound_queue_waiting"`
		InFlight int64 `json:"outbound_in_flight"`
		Open     *int  `json:"outbound_open_connections"`
	}
	output := controlTestCommand(t, binary, site, true, "--output", "json", "peer", "status", "both")
	decodeOne(t, output, &status)
	if status.Name != "both" || status.Inbound == nil || !status.Inbound.Paused || status.Outbound == nil ||
		status.Outbound.Address != "news.example.net:563" || status.Waiting != 0 || status.InFlight != 0 ||
		status.Open == nil || *status.Open != 0 {
		t.Errorf("peer status JSON = %s", output)
	}
	if strings.Contains(output, "fixture-password") || strings.Contains(output, "verifier") {
		t.Errorf("peer status JSON holds a secret: %s", output)
	}

	text := controlTestCommand(t, binary, site, true, "stats")
	output = controlTestCommand(t, binary, site, true, "stats", "--output", "json")
	var stats statsJSON
	decodeOne(t, output, &stats)
	listeners := map[string]string{
		"NNTP implicit TLS": stats.Listeners.NNTPImplicitTLS, "NNTP STARTTLS": stats.Listeners.NNTPStartTLS,
		"management HTTPS": stats.Listeners.ManagementHTTPS, "metrics HTTP": stats.Listeners.MetricsHTTP,
	}
	for label, address := range listeners {
		if want := statsLine(t, text, label); address != want {
			t.Errorf("JSON listener %s = %q, the text says %q", label, address, want)
		}
	}
	if stats.Admission.State != "running" || stats.Started.IsZero() || stats.UptimeSeconds < 0 {
		t.Errorf("stats JSON admission %+v, started %v, uptime %d", stats.Admission, stats.Started, stats.UptimeSeconds)
	}
	if stats.StorageFree == nil || *stats.StorageFree == 0 {
		t.Errorf("stats JSON has no free space:\n%s", output)
	}
	if stats.MinFree == nil || *stats.MinFree == 0 || stats.Certificate == nil || !stats.Certificate.After(time.Now()) || stats.Waiting == nil || *stats.Waiting != 0 {
		t.Errorf("stats JSON lacks the least free space, the end of the certificate or the control messages that wait:\n%s", output)
	}
	if want := `[{"name":"both","aborted":0},{"name":"up","aborted":0}]`; string(compactJSON(t, stats.Inbound)) != want {
		t.Errorf("stats JSON has the inbound peers %s, want %s", stats.Inbound, want)
	}
	var outbound []string
	for _, peer := range stats.Outbound {
		outbound = append(outbound, peer.Name)
		if peer.Waiting == nil || *peer.Waiting != 0 {
			t.Errorf("outbound %s waiting %v, want 0", peer.Name, peer.Waiting)
		}
	}
	if !reflect.DeepEqual(outbound, []string{"both", "down"}) {
		t.Errorf("stats JSON outbound peers %v, want both and down", outbound)
	}
	if string(stats.LegacyPeers) != "[]" {
		t.Errorf("stats JSON legacy peers %s, want an empty list", stats.LegacyPeers)
	}
	info, err := os.Stat(filepath.Join(site, "storage", "default.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	storage := stats.Storage
	if len(storage.Metabufs) != 1 || storage.Metabufs[0].Name != "default" || !reflect.DeepEqual(storage.Metabufs[0].Members, []string{"default"}) ||
		storage.Metabufs[0].CurrentMember == nil || *storage.Metabufs[0].CurrentMember != "default" ||
		storage.Metabufs[0].Horizon == nil || *storage.Metabufs[0].Horizon != 0 || string(storage.Metabufs[0].Oldest) != "null" {
		t.Errorf("stats JSON metabufs %+v", storage.Metabufs)
	}
	if len(storage.Buffers) != 1 || storage.Buffers[0].Name != "default" || storage.Buffers[0].Metabuf != "default" ||
		storage.Buffers[0].CapacityBytes != info.Size() || storage.Buffers[0].State != "active" || !storage.Buffers[0].Current ||
		storage.Buffers[0].UsedBytes != 0 || storage.Buffers[0].ReadyForRemoval == nil || *storage.Buffers[0].ReadyForRemoval {
		t.Errorf("stats JSON buffers %+v, want the default cycbuff of %d bytes", storage.Buffers, info.Size())
	}
}

// storage buffer list, reader list and group list print one JSON
// document each that describes the site, and reader list holds no
// verifier or password (US-09).
func TestListJSONOutput(t *testing.T) {
	t.Parallel()
	binary, site := outputSite(t)
	info, err := os.Stat(filepath.Join(site, "storage", "default.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	var buffers struct {
		Metabufs []struct {
			Name    string   `json:"name"`
			Members []string `json:"members"`
		} `json:"metabufs"`
		Buffers []struct {
			Name             string `json:"name"`
			Metabuf          string `json:"metabuf"`
			CapacityBytes    int64  `json:"capacity_bytes"`
			State            string `json:"state"`
			AutoRemove       bool   `json:"auto_remove"`
			ReadyForRemoval  bool   `json:"ready_for_removal"`
			RetainedArticles int    `json:"retained_articles"`
		} `json:"buffers"`
	}
	output := controlTestCommand(t, binary, site, true, "storage", "buffer", "list", "--output", "json")
	decodeOne(t, output, &buffers)
	if len(buffers.Metabufs) != 1 || buffers.Metabufs[0].Name != "default" || !reflect.DeepEqual(buffers.Metabufs[0].Members, []string{"default"}) ||
		len(buffers.Buffers) != 1 || buffers.Buffers[0].Name != "default" || buffers.Buffers[0].Metabuf != "default" ||
		buffers.Buffers[0].CapacityBytes != info.Size() || buffers.Buffers[0].State != "active" ||
		buffers.Buffers[0].AutoRemove || buffers.Buffers[0].ReadyForRemoval || buffers.Buffers[0].RetainedArticles != 0 {
		t.Errorf("buffer list JSON = %s, want the default buffer of %d bytes", output, info.Size())
	}

	var retained struct {
		Buffer   string            `json:"buffer"`
		Articles []json.RawMessage `json:"articles"`
	}
	output = controlTestCommand(t, binary, site, true, "--output", "json", "storage", "buffer", "list", "default")
	decodeOne(t, output, &retained)
	if retained.Buffer != "default" || retained.Articles == nil || len(retained.Articles) != 0 {
		t.Errorf("retained articles JSON = %s, want an empty list", output)
	}

	output = controlTestCommand(t, binary, site, true, "reader", "list", "--output", "json")
	var readers struct {
		Readers []struct {
			Username  string `json:"username"`
			Enabled   bool   `json:"enabled"`
			Groups    string `json:"groups"`
			Moderates string `json:"moderates"`
		} `json:"readers"`
		SiteLimits struct {
			Posts     int `json:"posts_per_hour"`
			Moderated int `json:"moderated_posts_per_hour"`
		} `json:"site_limits"`
	}
	decodeOne(t, output, &readers)
	if got, _ := json.Marshal(readers); string(got) != `{"readers":[{"username":"alice","enabled":true,"groups":"","moderates":""},`+
		`{"username":"bob","enabled":false,"groups":"local.*,!local.review","moderates":""}],"site_limits":{"posts_per_hour":60,"moderated_posts_per_hour":10}}` {
		t.Errorf("reader list JSON = %s", output)
	}
	accounts, err := os.ReadFile(filepath.Join(site, "nnrp", "readers.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	verifiers := regexp.MustCompile(`(?m)^\s*verifier: (\S+)$`).FindAllStringSubmatch(string(accounts), -1)
	if len(verifiers) != 2 {
		t.Fatalf("readers.yaml holds %d verifiers, want 2", len(verifiers))
	}
	text := controlTestCommand(t, binary, site, true, "reader", "list")
	for _, form := range []string{output, text} {
		for _, secret := range []string{verifiers[0][1], verifiers[1][1], "fixture-password", "verifier"} {
			if strings.Contains(form, secret) {
				t.Errorf("reader list shows %q:\n%s", secret, form)
			}
		}
	}

	output = controlTestCommand(t, binary, site, true, "group", "list", "--output=json")
	var groups struct {
		Groups []struct {
			Name       string `json:"name"`
			Moderated  bool   `json:"moderated"`
			Submission string `json:"submission,omitempty"`
		} `json:"groups"`
	}
	decodeOne(t, output, &groups)
	if got, _ := json.Marshal(groups); string(got) != `{"groups":[{"name":"local.review","moderated":true,"submission":"wrapped"},{"name":"local.test","moderated":false}]}` {
		t.Errorf("group list JSON = %s", output)
	}
}

// statsJSON is the part of the stats JSON document the tests read; the
// rest is decoded into json.RawMessage so unknown fields still fail.
type statsJSON struct {
	Listeners struct {
		NNTPImplicitTLS string `json:"nntp_implicit_tls"`
		NNTPStartTLS    string `json:"nntp_starttls"`
		ManagementHTTPS string `json:"management_https"`
		MetricsHTTP     string `json:"metrics_http"`
	} `json:"listeners"`
	Started       time.Time `json:"started"`
	UptimeSeconds int64     `json:"uptime_seconds"`
	Admission     struct {
		State  string            `json:"state"`
		Reason string            `json:"reason"`
		Failed []json.RawMessage `json:"failed"`
	} `json:"admission"`
	StorageFree   *uint64         `json:"storage_free_bytes"`
	MinFree       *int64          `json:"storage_min_free_bytes"`
	Certificate   *time.Time      `json:"certificate_ends"`
	Expiries      json.RawMessage `json:"expiry_runs"`
	Articles      json.RawMessage `json:"articles"`
	SpamFilter    json.RawMessage `json:"spam_filter"`
	Offers        json.RawMessage `json:"offers_deferred"`
	Transit       json.RawMessage `json:"transit_replies"`
	ReaderPosts   json.RawMessage `json:"reader_posts"`
	NNTP          json.RawMessage `json:"nntp_connections"`
	Web           json.RawMessage `json:"web_connections"`
	OverLimit     json.RawMessage `json:"posts_over_limit"`
	Forwarded     json.RawMessage `json:"posts_forwarded"`
	ForwardFailed json.RawMessage `json:"posts_forward_failed"`
	ControlChecks json.RawMessage `json:"control_checks"`
	Logins        json.RawMessage `json:"logins"`
	LoginsLocked  int             `json:"login_addresses_locked"`
	Proposals     *int            `json:"group_proposals"`
	Waiting       *int            `json:"control_messages_waiting"`
	Mail          json.RawMessage `json:"moderator_mail"`
	Commands      json.RawMessage `json:"reader_commands"`
	WebApps       json.RawMessage `json:"web_apps"`
	Inbound       json.RawMessage `json:"inbound"`
	WebReader     json.RawMessage `json:"web_reader"`
	Filing        json.RawMessage `json:"filing"`
	Spools        json.RawMessage `json:"spools"`
	Metabufs      json.RawMessage `json:"metabufs"`
	SyncRounds    int64           `json:"sync_rounds"`
	SyncWaiting   int             `json:"sync_round_waiting"`
	SyncOverdue   int64           `json:"sync_round_overdue_seconds"`
	SyncRound     json.RawMessage `json:"sync_round"`
	Databases     json.RawMessage `json:"databases"`
	ArticleStore  json.RawMessage `json:"article_store"`
	LegacyPeers   json.RawMessage `json:"legacy_peers"`
	Outbound      []struct {
		Name       string          `json:"name"`
		Accepted   int64           `json:"accepted"`
		Refused    int64           `json:"refused"`
		Deferred   int64           `json:"deferred"`
		NotQueued  int64           `json:"not_queued"`
		Aborted    int64           `json:"aborted"`
		Failures   json.RawMessage `json:"failures"`
		Dropped    json.RawMessage `json:"dropped"`
		Waiting    *int64          `json:"waiting"`
		Open       int             `json:"open_connections"`
		RoundTrips json.RawMessage `json:"round_trips"`
	} `json:"outbound"`
	Storage struct {
		Metabufs []struct {
			Name           string          `json:"name"`
			Members        []string        `json:"members"`
			Articles       *int64          `json:"articles"`
			Oldest         json.RawMessage `json:"oldest"`
			Newest         json.RawMessage `json:"newest"`
			CurrentMember  *string         `json:"current_member"`
			Horizon        *int64          `json:"horizon"`
			HorizonArrived *time.Time      `json:"horizon_arrived"`
		} `json:"metabufs"`
		Buffers []struct {
			Name            string          `json:"name"`
			Metabuf         string          `json:"metabuf"`
			State           string          `json:"state"`
			CapacityBytes   int64           `json:"capacity_bytes"`
			UsedBytes       int64           `json:"used_bytes"`
			DataBytes       int64           `json:"data_bytes"`
			Articles        *int64          `json:"articles"`
			Oldest          json.RawMessage `json:"oldest"`
			Newest          json.RawMessage `json:"newest"`
			Current         bool            `json:"current"`
			AutoRemove      bool            `json:"auto_remove"`
			ReadyForRemoval *bool           `json:"ready_for_removal"`
		} `json:"buffers"`
	} `json:"storage"`
}

// A command without JSON output refuses --output json as a usage error,
// before it looks for the running site, and --output takes only text and
// json (US-09).
func TestOutputJSONIsRefusedByOtherCommands(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"storage", "sync", "--output", "json"}, "gonn: --output json is not supported by gonn storage sync\n"},
		{[]string{"--output", "json", "reload"}, "gonn: --output json is not supported by gonn reload\n"},
		{[]string{"stats", "--output", "yaml"}, `invalid argument "yaml" for "--output" flag: must be text or json`},
	} {
		code, output := exitCodeOf(t, binary, site, tc.args...)
		if code != 2 || !strings.Contains(output, tc.want) {
			t.Errorf("gonn %v: exit %d, output %q; want exit 2 and %q", tc.args, code, output, tc.want)
		}
	}
	if code, output := exitCodeOf(t, binary, site, "storage", "rule", "list", "--output", "text"); code != 3 {
		t.Errorf("storage rule list --output text: exit %d, output %q; want it to look for the site", code, output)
	}
}

func compactJSON(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := json.Compact(&out, data); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
