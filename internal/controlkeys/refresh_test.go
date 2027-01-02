package controlkeys

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/keysource/keysourcetest"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// fetched is what the two sources gave: the keys, or an error.
func fetched(isc, dana any) []keysource.Answer {
	answer := func(address string, gave any) keysource.Answer {
		switch gave := gave.(type) {
		case error:
			return keysource.Answer{Address: address, Err: gave}
		case []pgpcontrol.Key:
			return keysource.Answer{Address: address, Keys: gave}
		}
		return keysource.Answer{Address: address}
	}
	return []keysource.Answer{answer(keysource.ISC, isc), answer(keysource.Dana, dana)}
}

func TestRefresh(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	de, big8 := set.keys[deKey].Key, set.keys[big8Key].Key
	set, _, err := set.Remove(site, deKey)
	if err != nil {
		t.Fatal(err)
	}
	old := keysourcetest.WithoutLastUserID(t, de)
	if set, _, err = set.Import(site, old, "de.comp.*", ""); err != nil {
		t.Fatal(err)
	}
	if set, _, err = set.SetEnabled(site, deKey, false); err != nil {
		t.Fatal(err)
	}
	own := madeKey(t, "subkey-expired.gpg")
	if set, _, err = set.Import(site, own, "example.*", ""); err != nil {
		t.Fatal(err)
	}
	forged := keysourcetest.WithUserID(t, old, "a forged name")
	new1, new2 := keysourcetest.NewKey(t, "news.announce.newgroups", 1024), keysourcetest.NewKey(t, "somebody else", 1024)
	// A signature that gonn cannot read may be a revocation.
	damaged, err := pgpcontrol.ParseKeyring(append(slices.Clone(de.Data), 0x88, 2, 4, 0x20))
	if err != nil {
		t.Fatal(err)
	}
	// One with a hash that gonn does not take, by the key's own ID.
	id, err := hex.DecodeString(de.ID)
	if err != nil {
		t.Fatal(err)
	}
	doubtful, err := pgpcontrol.ParseKeyring(slices.Concat(de.Data, []byte{0x88, 23, 4, 0x20, 1, 3, 0, 0, 0, 10, 9, 16}, id, []byte{0, 0, 0, 1, 1}))
	if err != nil {
		t.Fatal(err)
	}
	const addresses = "https://"
	type want struct {
		result RefreshResult
		reason string
		offers []string
	}
	for name, test := range map[string]struct {
		answers  []keysource.Answer
		de, big8 want
	}{
		"nothing new":      {fetched([]pgpcontrol.Key{big8, new2}, []pgpcontrol.Key{old}), want{result: RefreshUnchanged}, want{result: RefreshUnchanged}},
		"a forged name":    {fetched([]pgpcontrol.Key{big8}, []pgpcontrol.Key{forged}), want{result: RefreshUnchanged}, want{result: RefreshUnchanged}},
		"a new name":       {fetched([]pgpcontrol.Key{big8}, []pgpcontrol.Key{de}), want{result: RefreshUpdated}, want{result: RefreshUnchanged}},
		"one source fails": {fetched(errors.New("no route"), []pgpcontrol.Key{de}), want{result: RefreshUpdated}, want{result: RefreshFailed, reason: "no route"}},
		"another key":      {fetched([]pgpcontrol.Key{new1, new2}, []pgpcontrol.Key{old}), want{result: RefreshUnchanged}, want{RefreshNotFound, "", []string{new1.Fingerprint}}},
		"both keys":        {fetched([]pgpcontrol.Key{new1, big8, new1}, []pgpcontrol.Key{old}), want{result: RefreshUnchanged}, want{RefreshUnchanged, "", []string{new1.Fingerprint}}},
		"the same fingerprint": {fetched([]pgpcontrol.Key{big8}, []pgpcontrol.Key{keysourcetest.SameFingerprint(t, de)}),
			want{result: RefreshNotFound, reason: "do not import it"}, want{result: RefreshUnchanged}},
		"a copy that is no use": {fetched([]pgpcontrol.Key{big8}, []pgpcontrol.Key{damaged[0]}),
			want{result: RefreshFailed, reason: "no use"}, want{result: RefreshUnchanged}},
		"a copy that may be revoked": {fetched([]pgpcontrol.Key{big8}, []pgpcontrol.Key{doubtful[0]}),
			want{result: RefreshMayBeRevoked, reason: "switch the key off"}, want{result: RefreshUnchanged}},
		"not asked": {nil, want{result: RefreshFailed, reason: "not asked"}, want{result: RefreshFailed, reason: "not asked"}},
	} {
		t.Run(name, func(t *testing.T) {
			site := copyOf(t, site)
			before := files(t, site)
			next, refresh := set.Refresh(test.answers, time.Now())
			next, err := set.SaveRefreshed(site, set, next)
			if err != nil {
				t.Fatal(err)
			}
			for _, one := range refresh.Keys {
				want := want{result: RefreshNoAddress}
				switch one.Key.Fingerprint {
				case deKey:
					want = test.de
					if one.Key.Pattern != "de.comp.*" || one.Key.Enabled {
						t.Errorf("the settings changed: %s", one.Key)
					}
				case big8Key:
					want = test.big8
				}
				var offers []string
				for _, offered := range one.New {
					offers = append(offers, offered.Key.Fingerprint)
				}
				if one.Result != want.result || !strings.Contains(one.Reason, want.reason) || (one.Reason == "") != (want.reason == "") || !slices.Equal(offers, want.offers) {
					t.Errorf("%s: %s, %q, new %q; want %+v", one.Key, one.Result, one.Reason, offers, want)
				}
				if strings.HasPrefix(one.Address, addresses) != (want.result != RefreshNoAddress) {
					t.Errorf("%s: address %q", one.Key, one.Address)
				}
			}
			if len(refresh.Keys) != 3 {
				t.Errorf("%d keys, want 3", len(refresh.Keys))
			}
			after := files(t, site)
			if updated := len(refresh.Updated()) > 0; updated == bytes.Equal(before, after) {
				t.Errorf("updated %v, and the files changed: %v", refresh.Updated(), !bytes.Equal(before, after))
			}
			if got := load(t, site).List().Text(); got != next.List().Text() {
				t.Errorf("saved\n%s\nwant\n%s", got, next.List().Text())
			}
		})
	}
}

// A new key can be imported as it was offered, with the groups of the old one.
func TestANewKeyIsImportedAsItWasOffered(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	fresh := keysourcetest.NewKey(t, "news.announce.newgroups", 1024)
	_, refresh := set.Refresh(fetched([]pgpcontrol.Key{fresh}, []pgpcontrol.Key{}), time.Now())
	var offered NewKey
	for _, one := range refresh.Keys {
		if len(one.New) == 1 {
			offered = one.New[0]
		}
	}
	data, err := base64.StdEncoding.DecodeString(offered.File)
	if err != nil {
		t.Fatal(err)
	}
	public, err := pgpcontrol.ParseKeyFile(data)
	if err != nil {
		t.Fatal(err)
	}
	set, key, err := set.Import(site, public, offered.Key.Pattern, offered.Shown)
	if err != nil || key.Fingerprint != fresh.Fingerprint || key.Pattern != set.keys[big8Key].Pattern || !key.Enabled {
		t.Fatalf("imported %s, %v", key, err)
	}
	// It is offered once, and then the site has it.
	if _, refresh = set.Refresh(fetched([]pgpcontrol.Key{fresh}, []pgpcontrol.Key{}), time.Now()); strings.Contains(refresh.Text(), "a new key") {
		t.Errorf("offered again:\n%s", refresh.Text())
	}
}

// What an operator changes while the keys are fetched is not undone.
func TestARefreshOfOldKeysIsNotSaved(t *testing.T) {
	t.Parallel()
	site, set := newSite(t)
	full := set.keys[deKey]
	old := full
	old.Key = keysourcetest.WithoutLastUserID(t, full.Key)
	set = set.with(old)
	if err := set.saveKeyring(site); err != nil {
		t.Fatal(err)
	}
	next, _ := set.Refresh(fetched([]pgpcontrol.Key{}, []pgpcontrol.Key{full.Key}), time.Now())
	now, _, err := set.SetEnabled(site, deKey, false)
	if err != nil {
		t.Fatal(err)
	}
	before := files(t, site)
	if got, err := now.SaveRefreshed(site, set, next); err == nil || !got.same(now) || !bytes.Equal(files(t, site), before) {
		t.Errorf("saved over a change: %v", err)
	}
}

func files(t *testing.T, site string) []byte {
	t.Helper()
	var all []byte
	for _, name := range []string{KeyringFile, SettingsFile} {
		data, err := os.ReadFile(filepath.Join(site, name))
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, data...)
	}
	return all
}

func copyOf(t *testing.T, site string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(site)); err != nil {
		t.Fatal(err)
	}
	return dir
}
