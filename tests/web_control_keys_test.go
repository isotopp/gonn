package tests

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// openAdminBrowser switches the web admin interface of a running site on, and logs in
// with full access.
func openAdminBrowser(t *testing.T, binary, site string) *adminBrowser {
	t.Helper()
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "admin-secret\n")
	gonn("admin", "add", "kris", "--password-file", secret)
	gonn("config", "set", "web.address", "127.0.0.1:0")
	gonn("config", "set", "web.admin", "true")
	gonn("config", "set", "web.enabled", "true")
	b := &adminBrowser{t: t, base: "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS"), client: &http.Client{
		Transport: &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}, Timeout: daemonGuard(),
	}}
	script := regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(b.call(http.StatusOK, "GET", "/admin/", ""))
	if script == nil {
		t.Fatal("the page has no script")
	}
	b.build = script[1]
	b.call(http.StatusOK, "POST", "/admin/api/session", `{"name":"kris","password":"admin-secret"}`)
	return b
}

// checkingGnuPG is the GnuPG 1.4 for the tests, or without one a stand-in that finds
// each signature good and made with the key of de.*.
func checkingGnuPG(t *testing.T) string {
	t.Helper()
	if program := findGnuPG(); program != "" {
		return program
	}
	t.Log("with a stand-in for GnuPG 1.4")
	program := filepath.Join(t.TempDir(), "gpg1")
	writeFile(t, program, `#!/bin/sh
case "$*" in
*--verify*)
	cat >/dev/null
	echo '[GNUPG:] GOODSIG D3033C99 x'
	echo "[GNUPG:] VALIDSIG `+deKey+` 2026-12-01 $(date +%s) 0 3 0 1 1 01 `+deKey+`" ;;
*) echo 'gpg (GnuPG) 1.4.23' ;;
esac
`)
	if err := os.Chmod(program, 0700); err != nil {
		t.Fatal(err)
	}
	return program
}

// The key of de.* is removed, imported, switched and narrowed in the browser. Real
// messages show what each means, and the journal has each change.
func TestControlKeysInTheBrowser(t *testing.T) {
	t.Parallel()
	s, send := startSignedSite(t, checkingGnuPG(t), "de.admin.news.announce", "de.admin.net-abuse.announce")
	b := openAdminBrowser(t, s.binary, s.site)
	const path = "/admin/api/control-keys"
	// key returns the state of the key of de.*, whose mark the next change sends.
	key := func() (state struct {
		Pattern string
		Enabled bool
		Weak    bool
		Bits    int
	}) {
		t.Helper()
		var list struct {
			Keys []struct {
				Mark  string
				State json.RawMessage
			}
		}
		if err := json.Unmarshal([]byte(b.call(http.StatusOK, "GET", path, "")), &list); err != nil {
			t.Fatal(err)
		}
		b.mark = "none"
		for _, key := range list.Keys {
			if strings.Contains(string(key.State), deKey) {
				b.mark = key.Mark
				if err := json.Unmarshal(key.State, &state); err != nil {
					t.Fatal(err)
				}
			}
		}
		return state
	}
	waits := func(id, why string) {
		t.Helper()
		for line := range strings.Lines(s.pending()) {
			if strings.HasPrefix(line, id+"\t") && strings.Contains(line, "\t"+why) {
				return
			}
		}
		t.Fatalf("%s does not wait as %q:\n%s", id, why, s.pending())
	}

	if got := key(); !got.Enabled || got.Pattern != "de.*" || !got.Weak || got.Bits != 1024 {
		t.Fatalf("the key of a new site: %+v", got)
	}
	b.call(http.StatusOK, "DELETE", path+"/"+deKey, "")
	b.call(http.StatusConflict, "POST", path+"/"+deKey+"/enable", "") // The mark is an old one.
	if key(); b.mark != "none" {
		t.Fatal("the key is still there")
	}
	waits(send("de-rmgroup"), "unknown key: no key 7536EAB5D3033C99")

	data, err := os.ReadFile(filepath.Join("..", "internal", "controlkeys", "keys", "de.asc"))
	if err != nil {
		t.Fatal(err)
	}
	file := base64.StdEncoding.EncodeToString(data)
	var offer struct {
		Key struct {
			Fingerprint string
			UserIDs     []string `json:"user_ids"`
		}
		Shown string
	}
	if err := json.Unmarshal([]byte(b.call(http.StatusOK, "POST", path+"/look", `{"file":"`+file+`","pattern":"de.*"}`)), &offer); err != nil ||
		offer.Key.Fingerprint != deKey || len(offer.Key.UserIDs) != 2 {
		t.Fatalf("offered %+v, %v", offer, err)
	}
	if got := b.call(http.StatusUnprocessableEntity, "PUT", path+"/"+deKey, `{"file":"`+file+`","pattern":"de.*,comp.*","shown":"`+offer.Shown+`"}`); !strings.Contains(got, "not the key that was shown") {
		t.Fatalf("other groups than shown: %s", got)
	}
	b.call(http.StatusOK, "PUT", path+"/"+deKey, `{"file":"`+file+`","pattern":"de.*","shown":"`+offer.Shown+`"}`)

	key()
	b.call(http.StatusOK, "POST", path+"/"+deKey+"/disable", "")
	if got := key(); got.Enabled {
		t.Fatal("the key is still on")
	}
	waits(send("de-newgroup"), "key switched off")
	const added = "de.comp.hardware.massenspeicher\t"
	if got := s.command("group", "list"); strings.Contains(got, added) {
		t.Fatalf("a message took effect while its key was off:\n%s", got)
	}

	b.call(http.StatusOK, "POST", path+"/"+deKey+"/enable", "")
	send("de-checkgroups")
	if got := s.command("group", "list"); !strings.Contains(got, added) || strings.Contains(got, "de.admin.net-abuse.announce\t") {
		t.Fatalf("a genuine message took no effect:\n%s", got)
	}

	key()
	b.call(http.StatusUnprocessableEntity, "POST", path+"/"+deKey+"/pattern", `{"pattern":"*"}`)
	b.call(http.StatusOK, "POST", path+"/"+deKey+"/pattern", `{"pattern":"de.comp.*"}`)
	s.command("group", "control", "key", "remove", big8Key)
	if got := b.call(http.StatusOK, "POST", path+"/defaults", ""); !strings.Contains(got, "installed "+big8Key) || !strings.Contains(got, "kept "+deKey) {
		t.Errorf("the default keys: %s", got)
	}
	if got := key(); !got.Enabled || got.Pattern != "de.comp.*" {
		t.Errorf("in the end: %+v", got)
	}

	var journal struct {
		Entries []struct {
			Action, Error string
			About         []string
		}
	}
	if err := json.Unmarshal([]byte(b.call(http.StatusOK, "GET", "/admin/api/journal?by=kris", "")), &journal); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range journal.Entries {
		line := entry.Action + " " + strings.Join(entry.About, " ")
		if entry.Error != "" {
			line += " failed"
		}
		got = append(got, strings.TrimSpace(line))
	}
	want := []string{"controlkey.defaults", "controlkey.pattern " + deKey, "controlkey.pattern " + deKey + " failed", "controlkey.enable " + deKey,
		"controlkey.disable " + deKey, "controlkey.import " + deKey, "controlkey.import " + deKey + " failed", "controlkey.remove " + deKey}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the journal has\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
