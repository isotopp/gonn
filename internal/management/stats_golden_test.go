package management

import (
	"encoding/json"
	"errors"
	"flag"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gonn/internal/counters"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// golden compares got with the file testdata/name, or rewrites the file
// with -update. The files were written by the code before the stats
// command carried structured data, so they pin its text output.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("text differs from %s:\ngot:\n%s\nwant:\n%s", path, got, want)
	}
}

// goldenCountersFixture has every kind of counters line: percentiles with
// and without observations, a failed admission, a peer whose waiting
// count could not be read and durations that round.
func goldenCountersFixture() counters.Snapshot {
	c := admissionFixture()
	c.Started = time.Now().Add(-(time.Hour + 2*time.Minute + 3*time.Second + 400*time.Millisecond))
	c.Accepted, c.AcceptedBytes, c.Refused, c.Rejected, c.Deferred = 12, 34567, 3, 2, 1
	c.StorageFree = 123456789012
	c.Filings.Busy = 3*time.Millisecond + 456*time.Microsecond
	c.Peers[0].Accepted, c.Peers[0].Refused, c.Peers[0].Deferred, c.Peers[0].Waiting = 7, 1, 2, 5
	stuck := counters.Peer{Name: "stuck.example", WaitingErr: errors.New("open queue:\nlocked")}
	stuck.RoundTrips[counters.CommandIHAVE] = observed(2 * time.Second)
	c.Peers = []counters.Peer{c.Peers[0], stuck}
	return c
}

// roundTrip passes counters through JSON, as the control reply carries
// them from the daemon to the client.
func roundTrip(t *testing.T, c Counters) Counters {
	t.Helper()
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Counters
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestCountersMatchTheGoldenCopy(t *testing.T) {
	golden(t, "counters.txt", roundTrip(t, countersOf(goldenCountersFixture(), time.Now())).Text())
}

// The JSON form has snake-case names, counts and sizes as numbers,
// durations in seconds, times in RFC 3339, and null with an error beside
// it for a value that could not be read.
func TestCountersJSON(t *testing.T) {
	started := time.Date(2026, time.December, 14, 10, 0, 0, 0, time.UTC)
	fixture := goldenCountersFixture()
	fixture.Started = started
	data, err := json.Marshal(countersOf(fixture, started.Add(90*time.Minute+400*time.Millisecond)))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Started       string  `json:"started"`
		UptimeSeconds float64 `json:"uptime_seconds"`
		Admission     struct {
			State  string `json:"state"`
			Reason string `json:"reason"`
			Failed []struct {
				Store string `json:"store"`
				Error string `json:"error"`
			} `json:"failed"`
		} `json:"admission"`
		StorageFree *uint64          `json:"storage_free_bytes"`
		Articles    map[string]int64 `json:"articles"`
		SpamFilter  struct {
			Check struct{ Count int64 } `json:"check"`
			Keys  []map[string]any      `json:"keys"`
		} `json:"spam_filter"`
		Offers  map[string]int64 `json:"offers_deferred"`
		Transit map[string]struct {
			Count int64    `json:"count"`
			P50   *float64 `json:"p50_seconds"`
			P99   *float64 `json:"p99_seconds"`
		} `json:"transit_replies"`
		OverLimit     map[string]int64 `json:"posts_over_limit"`
		Forwarded     int64            `json:"posts_forwarded"`
		ForwardFailed map[string]int64 `json:"posts_forward_failed"`
		ControlChecks struct {
			Ready    *bool            `json:"ready"`
			GnuPG    *string          `json:"gnupg_version"`
			Reason   string           `json:"reason"`
			Messages map[string]int64 `json:"messages"`
			Applied  int64            `json:"applied"`
			Older    int64            `json:"older"`
			Queue    int64            `json:"queue_full"`
		} `json:"control_checks"`
		Proposals *int `json:"group_proposals"`
		WebReader struct {
			Requests  map[string]int64 `json:"requests"`
			Running   int64            `json:"running"`
			OverLimit map[string]int64 `json:"over_limit"`
			Sessions  int              `json:"sessions_active"`
			Databases int              `json:"databases_open"`
			Menu      struct{ Count int64 }
			Calls     []struct {
				Call     string
				Requests map[string]int64
				Duration struct{ Count int64 }
			}
		} `json:"web_reader"`
		Filing struct {
			Batches     int64   `json:"batches"`
			Items       int64   `json:"items"`
			BusySeconds float64 `json:"busy_seconds"`
		} `json:"filing"`
		Spools []struct {
			Name        string  `json:"name"`
			Syncs       int64   `json:"syncs"`
			SyncSeconds float64 `json:"sync_seconds"`
		} `json:"spools"`
		SyncRounds int64 `json:"sync_rounds"`
		Databases  []struct {
			Database string `json:"database"`
			Peer     string `json:"peer"`
			Syncs    int64  `json:"syncs"`
		} `json:"databases"`
		ArticleStore map[string]int64 `json:"article_store"`
		LegacyPeers  []map[string]any `json:"legacy_peers"`
		Outbound     []struct {
			Name         string                           `json:"name"`
			Accepted     int64                            `json:"accepted"`
			Waiting      *int64                           `json:"waiting"`
			WaitingError string                           `json:"waiting_error"`
			Open         *int                             `json:"open_connections"`
			RoundTrips   map[string]struct{ Count int64 } `json:"round_trips"`
		} `json:"outbound"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	takethis := got.Transit["takethis"]
	switch {
	case got.Started != "2026-12-14T10:00:00Z", got.UptimeSeconds != 5400:
		t.Errorf("started %q, uptime %v", got.Started, got.UptimeSeconds)
	case got.Admission.State != "failed" || got.Admission.Reason != "metadata database failed" || len(got.Admission.Failed) != 2 ||
		got.Admission.Failed[0].Store != "cycbuff:default" || got.Admission.Failed[0].Error != "buffer sync failed: input/output error":
		t.Errorf("admission %+v", got.Admission)
	case !maps.Equal(got.OverLimit, map[string]int64{"posts": 4, "moderated": 1}):
		t.Errorf("posts over limit %v", got.OverLimit)
	case got.Forwarded != 5 || len(got.ForwardFailed) != 8 || got.ForwardFailed["prepare"] != 2 || got.ForwardFailed["connect"] != 1:
		t.Errorf("posts forwarded %d, failed %v", got.Forwarded, got.ForwardFailed)
	case got.ControlChecks.Ready == nil || *got.ControlChecks.Ready || got.ControlChecks.GnuPG == nil || *got.ControlChecks.GnuPG != "",
		got.ControlChecks.Reason != "no key is switched on", got.ControlChecks.Applied != 3, got.ControlChecks.Older != 1, got.ControlChecks.Queue != 4,
		!maps.Equal(got.ControlChecks.Messages, map[string]int64{"good_signature": 0, "key_switched_off": 0, "wrong_hierarchy": 0,
			"unknown_key": 0, "cannot_be_checked": 2, "unsigned": 6, "bad_signature": 0}):
		t.Errorf("control checks %+v", got.ControlChecks)
	case !maps.Equal(got.WebReader.Requests, map[string]int64{"ok": 2, "refused": 7, "failed": 1, "aborted": 7}),
		!maps.Equal(got.WebReader.OverLimit, map[string]int64{"user": 3, "site": 1}),
		got.WebReader.Running != 2, got.WebReader.Sessions != 4, got.WebReader.Databases != 5, got.WebReader.Menu.Count != 2,
		len(got.WebReader.Calls) != 2, got.WebReader.Calls[0].Call != "POST /marks", got.WebReader.Calls[1].Duration.Count != 2:
		t.Errorf("web reader %+v", got.WebReader)
	case got.Articles["accepted"] != 12 || got.Articles["accepted_bytes"] != 34567 || got.Articles["deferred"] != 1 || got.Articles["spam_reported"] != 8:
		t.Errorf("articles %v", got.Articles)
	case got.StorageFree == nil || *got.StorageFree != 123456789012:
		t.Errorf("free space %v", got.StorageFree)
	case got.SpamFilter.Check.Count != 2 || !reflect.DeepEqual(got.SpamFilter.Keys, []map[string]any{{"check": "body", "keys": 1234.0, "dropped": 6.0}}):
		t.Errorf("spam filter %+v", got.SpamFilter)
	case got.Proposals == nil || *got.Proposals != 7:
		t.Errorf("group proposals %v", got.Proposals)
	case !maps.Equal(got.Offers, map[string]int64{"in_transfer": 9, "admission_stopped": 8, "store_error": 6}):
		t.Errorf("deferred offers %v", got.Offers)
	case takethis.Count != 3 || takethis.P50 == nil || *takethis.P50 != 0.000175 || got.Transit["ihave"].P50 != nil:
		t.Errorf("transit replies %+v", got.Transit)
	case got.Filing.Batches != 2 || got.Filing.Items != 3 || got.Filing.BusySeconds != 0.003456:
		t.Errorf("filing %+v", got.Filing)
	case len(got.Spools) != 1 || got.Spools[0].Name != "default" || got.Spools[0].SyncSeconds != 0.004:
		t.Errorf("spools %+v", got.Spools)
	case got.SyncRounds != 3 || len(got.Databases) != 3 || got.Databases[2].Peer != "down.example":
		t.Errorf("sync rounds %d, databases %+v", got.SyncRounds, got.Databases)
	case !maps.Equal(got.ArticleStore, map[string]int64{"size_bytes": 5_000_000, "log_written_bytes": 300,
		"flush_written_bytes": 200, "compaction_written_bytes": 1000, "compaction_debt_bytes": 70}):
		t.Errorf("article store %v", got.ArticleStore)
	case !reflect.DeepEqual(got.LegacyPeers, []map[string]any{
		{"name": "both.example", "from": []any{"news.example.org", "192.0.2.0/28"}, "outbound": "news.example.org:119"},
		{"name": "sender.example", "from": []any{"192.0.2.17"}, "outbound": ""},
		{"name": "taker.example", "from": []any{}, "outbound": "[2001:db8::1]:8119"},
	}):
		t.Errorf("legacy peers %v", got.LegacyPeers)
	case len(got.Outbound) != 2 || *got.Outbound[0].Waiting != 5 || got.Outbound[1].Waiting != nil ||
		got.Outbound[1].WaitingError != "open queue:\nlocked" || got.Outbound[1].RoundTrips["ihave"].Count != 1 ||
		got.Outbound[0].Open == nil || *got.Outbound[0].Open != 3 || got.Outbound[1].Open == nil || *got.Outbound[1].Open != 0:
		t.Errorf("outbound %+v", got.Outbound)
	}
}
