package adminapi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/keysource"
)

const (
	deKey   = "5BB05288BF55194F667DC2AE16262825"
	big8Key = "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7"
	newKey  = "0123456789ABCDEF0123456789ABCDEF01234567"
)

// addKeys gives the stand-in for the daemon the keys of the examples: the default
// ones, one that expired and one that is off and revoked. Both have hostile names.
func (a *api) addKeys() *controlkeys.List {
	list := &controlkeys.List{Keys: []controlkeys.Info{
		{Fingerprint: "00112233445566778899AABBCCDDEEFF00112233", KeyID: "CCDDEEFF00112233", Type: "RSA 2048", Algorithm: "RSA", Bits: 2048,
			Created: time.Date(2012, 2, 29, 12, 0, 0, 0, time.UTC), UserIDs: []string{"<img src=x onerror=boom()>"},
			Pattern: "example.*,!example.local.*", Enabled: true, Validity: "expired"},
		{Fingerprint: deKey, KeyID: "7536EAB5D3033C99", Type: "RSA 1024", Algorithm: "RSA", Bits: 1024, Weak: true,
			Created: time.Date(1996, 5, 18, 0, 0, 0, 0, time.UTC), UserIDs: []string{"de.admin.news.announce", "<moderator@dana.de>"}, Pattern: "de.*", Enabled: true},
		{Fingerprint: big8Key, KeyID: "FAFE7B550C18C8B7", Type: "RSA 4096", Algorithm: "RSA", Bits: 4096,
			Created: time.Date(2021, 3, 14, 0, 0, 0, 0, time.UTC), UserIDs: []string{"news.announce.newgroups"},
			Pattern: "comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*", Enabled: true},
		{Fingerprint: "FFEEDDCCBBAA99887766554433221100FFEEDDCC", KeyID: "33221100FFEEDDCC", Type: "DSA 1024", Algorithm: "DSA", Bits: 1024, Weak: true,
			Created: time.Date(2001, 9, 9, 1, 46, 40, 0, time.UTC), UserIDs: []string{"<script>boom()</script>"}, Pattern: "alt.*", Validity: "revoked"},
	}}
	a.act = func(req control.Request) (control.Response, error) {
		var data any
		switch req.Action {
		case "controlkey.list":
			data = list
		case "controlkey.look":
			data = controlkeys.Offer{Shown: newKey + " 5f2c", Key: controlkeys.Info{
				Fingerprint: newKey, KeyID: newKey[24:], Type: "RSA 3072", Algorithm: "RSA", Bits: 3072, Created: time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC),
				UserIDs: []string{"example.admin", "<b>Trust me</b>"}, Pattern: "example.*", Enabled: true}}
		case "controlkey.refresh":
			data = refreshed(list.Keys)
		default:
			return control.Response{Output: "done\n"}, nil
		}
		text, err := json.Marshal(data)
		return control.Response{Data: text}, err
	}
	return list
}

// refreshed has each result of a refresh, and a new key with a hostile name.
func refreshed(keys []controlkeys.Info) controlkeys.Refresh {
	fresh := controlkeys.NewKey{File: "eA==", Offer: controlkeys.Offer{Shown: newKey + " 5f2c", Key: controlkeys.Info{
		Fingerprint: newKey, KeyID: newKey[24:], Type: "RSA 3072", Algorithm: "RSA", Bits: 3072, Created: time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC),
		UserIDs: []string{"news.announce.newgroups", "<b>Trust me</b>"}, Pattern: keys[2].Pattern, Enabled: true}}}
	return controlkeys.Refresh{Keys: []controlkeys.Refreshed{
		{Key: keys[0], Result: controlkeys.RefreshNoAddress, New: []controlkeys.NewKey{}},
		{Key: keys[1], Result: controlkeys.RefreshFailed, Address: keysource.Dana, Reason: "no answer in 15s <i>", New: []controlkeys.NewKey{}},
		{Key: keys[2], Result: controlkeys.RefreshNotFound, Address: keysource.ISC, New: []controlkeys.NewKey{fresh}},
		{Key: keys[3], Result: controlkeys.RefreshUpdated, Address: keysource.ISC, New: []controlkeys.NewKey{}},
	}}
}

type keyAnswer struct {
	Keys []struct {
		Mark     string
		State    controlkeys.Info
		Validity string
	}
}

func TestTheExamplesOfControlKeys(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.addKeys()
		full := a.session(a.identity("kris"))
		checkExample(t, "control-keys.json", []byte(a.expect(200, "", "GET", "control-keys", "", full).body))
		checkExample(t, "control-key-offer.json", []byte(a.expect(200, "", "POST", "control-keys/look", `{"file":"eA==","pattern":"example.*"}`, full, jsonType).body))
		started := a.expect(200, "", "POST", "control-keys/refresh", "", full, jsonType)
		var job struct {
			ID     int
			State  string
			Answer json.RawMessage
		}
		if err := json.Unmarshal([]byte(started.body), &job); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if err := json.Unmarshal([]byte(a.expect(200, "", "GET", fmt.Sprintf("jobs/%d", job.ID), "", full).body), &job); err != nil || job.State != "done" {
			t.Fatalf("%+v, %v", job, err)
		}
		checkExample(t, "control-keys-refresh.json", job.Answer)
	})
}

func TestControlKeyCalls(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		list := a.addKeys()
		full := a.session(a.identity("kris"))
		var all keyAnswer
		if err := json.Unmarshal([]byte(a.expect(200, "", "GET", "control-keys", "", full).body), &all); err != nil || len(all.Keys) != 4 {
			t.Fatal(all, err)
		}
		de := all.Keys[1]
		if one := a.expect(200, "", "GET", "control-keys/"+deKey, "", full); markOf(t, one) != de.Mark {
			t.Errorf("one key has another mark than in the list: %s", one.body)
		}
		a.expect(404, "not_found", "GET", "control-keys/"+newKey, "", full)

		a.runs = nil
		take := `{"file":"eA==","pattern":"example.*","shown":"` + newKey + ` 5f2c"}`
		a.expect(200, "", "PUT", "control-keys/"+newKey, take, full, jsonType, markHeader(noMark))
		a.expect(200, "", "POST", "control-keys/"+deKey+"/disable", "", full, jsonType, markHeader(de.Mark))
		a.expect(200, "", "POST", "control-keys/"+deKey+"/enable", "", full, jsonType, markHeader(de.Mark))
		a.expect(200, "", "POST", "control-keys/"+deKey+"/pattern", `{"pattern":"de.comp.*"}`, full, jsonType, markHeader(de.Mark))
		a.expect(200, "", "DELETE", "control-keys/"+deKey, "", full, markHeader(de.Mark))
		a.expect(200, "", "POST", "control-keys/defaults", "", full, jsonType)
		want := []control.Request{
			{Action: "controlkey.import", Args: []string{"eA==", "example.*", newKey + " 5f2c"}},
			{Action: "controlkey.disable", Args: []string{deKey}},
			{Action: "controlkey.enable", Args: []string{deKey}},
			{Action: "controlkey.pattern", Args: []string{deKey, "de.comp.*"}},
			{Action: "controlkey.remove", Args: []string{deKey}},
			{Action: "controlkey.defaults"},
		}
		if got := a.changesRun(); !reflect.DeepEqual(got, want) {
			t.Errorf("ran %q; want %q", got, want)
		}

		// None of these reaches the daemon.
		a.runs = nil
		a.expect(400, "bad_request", "PUT", "control-keys/"+newKey, `{"file":"eA==","pattern":"example.*"}`, full, jsonType, markHeader(noMark))
		a.expect(400, "bad_request", "PUT", "control-keys/"+newKey[:39]+"8", take, full, jsonType, markHeader(noMark))
		// The actions take a part of a fingerprint too, so that it names a key that is there.
		for _, name := range []string{deKey, "16262825", "0x16262825", "d3033c99", big8Key[:8]} {
			a.expect(409, "changed", "POST", "control-keys/"+name+"/enable", "", full, jsonType, markHeader(noMark))
		}
		a.expect(409, "changed", "PUT", "control-keys/"+deKey, take, full, jsonType, markHeader(noMark))
		// The key expires. That is no change, and one of the groups is.
		list.Keys[1].Validity = "expired"
		a.expect(200, "", "POST", "control-keys/"+deKey+"/enable", "", full, jsonType, markHeader(de.Mark))
		list.Keys[1].Pattern = "de.alt.*"
		a.expect(409, "changed", "POST", "control-keys/"+deKey+"/enable", "", full, jsonType, markHeader(de.Mark))
		if got := a.changesRun(); len(got) != 1 {
			t.Errorf("ran %q", got)
		}
	})
}

func markOf(t *testing.T, r reply) string {
	t.Helper()
	var got marked
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		t.Fatal(err)
	}
	return got.Mark
}

// changesRun returns the actions that ran and that change something.
func (a *api) changesRun() []control.Request {
	var changes []control.Request
	for _, ran := range a.ran() {
		if changesSite(ran.Action) {
			changes = append(changes, ran.Request)
		}
	}
	return changes
}
