package tests

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/keysource/keysourcetest"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

func publishedKey(t *testing.T, name string) pgpcontrol.Key {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "internal", "controlkeys", "keys", name))
	if err != nil {
		t.Fatal(err)
	}
	key, err := pgpcontrol.ParseKeyFile(data)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// The keys are fetched from a server of the test: by the command, which installs a
// new key only if told so, and in the browser.
func TestRefreshOfTheControlKeys(t *testing.T) {
	t.Parallel()
	de, big8 := publishedKey(t, "de.asc"), publishedKey(t, "big8.asc")
	fresh := keysourcetest.NewKey(t, "news.announce.newgroups", 2048)
	newer := keysourcetest.NewKey(t, "news.announce.newgroups", 2048)
	var isc, dana atomic.Value // http.HandlerFunc
	isc.Store(keysourcetest.Text(big8, fresh))
	dana.Store(keysourcetest.Text(de))
	mux := http.NewServeMux()
	mux.HandleFunc("/isc", func(w http.ResponseWriter, r *http.Request) { isc.Load().(http.HandlerFunc)(w, r) })
	mux.HandleFunc("/dana", func(w http.ResponseWriter, r *http.Request) { dana.Load().(http.HandlerFunc)(w, r) })
	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)
	certificate := filepath.Join(t.TempDir(), "server.pem")
	writeFile(t, certificate, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})))

	s := startControlSiteWith(t, buildFaultsTestBinary(t), nil)
	setFaults(t, s.site, "keys "+server.URL+" "+certificate)
	s.command("group", "control", "key", "remove", deKey)
	old := filepath.Join(t.TempDir(), "old.asc")
	writeFile(t, old, string(keysourcetest.WithoutLastUserID(t, de).Armor()))
	s.command("group", "control", "key", "import", old, "--pattern", "de.comp.*")
	s.command("group", "control", "key", "disable", deKey)
	listed := func(fingerprint string) string {
		t.Helper()
		for line := range strings.Lines(s.command("group", "control", "key", "list")) {
			if strings.HasPrefix(line, fingerprint+"\t") {
				return line
			}
		}
		return ""
	}
	says := func(out string, want ...string) {
		t.Helper()
		for _, text := range want {
			if !strings.Contains(out, text) {
				t.Fatalf("the refresh does not say %q:\n%s", text, out)
			}
		}
	}

	refresh := []string{"group", "control", "key", "refresh"}
	says(s.command(refresh...), "for de.comp.*, off: updated\n", ": unchanged\n", "a new key for comp.*", fresh.Fingerprint, "not found at ")
	if line := listed(deKey); !strings.HasPrefix(line, deKey+"\toff\tde.comp.*\t") || !strings.Contains(line, de.UserIDs[1]) {
		t.Fatalf("the key of de.*: %s", line)
	}
	if listed(fresh.Fingerprint) != "" {
		t.Fatal("a new key was installed without a question")
	}
	says(s.command("admin", "log"), "controlkey.refresh\t"+deKey+"\told=", deKey[len(deKey)-16:]+".names=")
	says(controlTestCommand(t, s.binary, s.site, false, append(refresh, "--accept", newer.Fingerprint)...), "none was installed")
	says(s.command(append(refresh, "--accept", strings.ToLower(fresh.Fingerprint))...), "imported "+fresh.Fingerprint)
	if line := listed(fresh.Fingerprint); !strings.HasPrefix(line, fresh.Fingerprint+"\ton\tcomp.*,humanities.*") {
		t.Fatalf("the new key: %s", line)
	}

	// One server fails, and the other is used all the same.
	before := s.command("group", "control", "key", "list")
	dana.Store(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	isc.Store(keysourcetest.Text(big8, fresh, newer))
	says(s.command(refresh...), "failed, and left as it was", "503", newer.Fingerprint)
	if after := s.command("group", "control", "key", "list"); after != before {
		t.Fatalf("the keys changed:\n%s", after)
	}

	b := openAdminBrowser(t, s.binary, s.site)
	var started struct{ ID json.Number }
	if err := json.Unmarshal([]byte(b.call(http.StatusOK, "POST", "/admin/api/control-keys/refresh", "")), &started); err != nil {
		t.Fatal(err)
	}
	var job struct {
		State  string
		Answer struct {
			Keys []struct {
				New []struct {
					Key         struct{ Fingerprint, Pattern string }
					File, Shown string
				}
			}
		}
	}
	for deadline := time.Now().Add(daemonGuard()); job.State != "done"; time.Sleep(20 * time.Millisecond) {
		if err := json.Unmarshal([]byte(b.call(http.StatusOK, "GET", "/admin/api/jobs/"+started.ID.String(), "")), &job); err != nil {
			t.Fatal(err)
		}
		if job.State == "failed" || time.Now().After(deadline) {
			t.Fatalf("the job: %+v", job)
		}
	}
	for _, key := range job.Answer.Keys {
		for _, offered := range key.New {
			if listed(offered.Key.Fingerprint) != "" {
				continue // Two keys have the same name, so both offer it.
			}
			body, err := json.Marshal(map[string]string{"file": offered.File, "pattern": offered.Key.Pattern, "shown": offered.Shown})
			if err != nil {
				t.Fatal(err)
			}
			b.mark = "none"
			b.call(http.StatusOK, "PUT", "/admin/api/control-keys/"+offered.Key.Fingerprint, string(body))
		}
	}
	if listed(newer.Fingerprint) == "" {
		t.Fatalf("the browser was not offered the newer key: %+v", job)
	}
}
