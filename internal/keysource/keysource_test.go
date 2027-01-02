package keysource_test

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/keysource/keysourcetest"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// key returns the entry for a file, and the key in it.
func key(t *testing.T, file string) (keysource.Key, pgpcontrol.Key) {
	t.Helper()
	for _, known := range keysource.Keys() {
		if known.File == file {
			public, err := controlkeys.Embedded(known)
			if err != nil {
				t.Fatal(err)
			}
			return known, public
		}
	}
	t.Fatalf("no key has the file %s", file)
	return keysource.Key{}, pgpcontrol.Key{}
}

func TestFind(t *testing.T) {
	t.Parallel()
	known, de := key(t, "de.asc")
	_, big8 := key(t, "big8.asc")
	newer := keysourcetest.WithUserID(t, de, "news")
	successor := keysourcetest.NewKey(t, known.UserID, 2048)
	forged := keysourcetest.SameFingerprint(t, de)
	if forged.Fingerprint != de.Fingerprint || forged.Bits == de.Bits {
		t.Fatalf("the forged key is %s, %s", forged.Fingerprint, forged.Type)
	}
	otherAlgorithm := de
	otherAlgorithm.Algorithm = "DSA"
	for _, test := range []struct {
		name      string
		published []pgpcontrol.Key
		want      *pgpcontrol.Key
		others    int
	}{
		{"nothing", nil, nil, 0},
		{"only another hierarchy", []pgpcontrol.Key{big8}, nil, 0},
		{"the key", []pgpcontrol.Key{big8, de}, &de, 0},
		{"a newer copy", []pgpcontrol.Key{newer}, &newer, 0},
		{"twice", []pgpcontrol.Key{newer, de}, &newer, 0},
		{"another fingerprint", []pgpcontrol.Key{big8, successor}, nil, 1},
		{"both", []pgpcontrol.Key{successor, de}, &de, 1},
		{"another size", []pgpcontrol.Key{forged}, nil, 1},
		{"another size first", []pgpcontrol.Key{forged, de}, &de, 1},
		{"another algorithm", []pgpcontrol.Key{otherAlgorithm}, nil, 1},
	} {
		got, found, others := known.Find(test.published)
		if found != (test.want != nil) || len(others) != test.others {
			t.Errorf("%s: found %v, %d others; want %d", test.name, found, len(others), test.others)
		}
		if test.want != nil && !slices.Equal(got.Data, test.want.Data) {
			t.Errorf("%s: another key", test.name)
		}
	}
}

// A copy that is no use does not hide a good one, and is found if it is alone.
func TestFindPrefersAUsableCopy(t *testing.T) {
	t.Parallel()
	known, nl := key(t, "nl.asc")
	broken := keysourcetest.Unusable(t, nl)
	for _, published := range [][]pgpcontrol.Key{{broken, nl}, {nl, broken}} {
		if got, found, others := known.Find(published); !found || got.Unusable() != nil || len(others) != 0 {
			t.Errorf("found %v, %v, %d others", found, got.Unusable(), len(others))
		}
	}
	if got, found, _ := known.Find([]pgpcontrol.Key{broken}); !found || got.Unusable() == nil {
		t.Errorf("alone: found %v", found)
	}
}

func TestFetch(t *testing.T) {
	t.Parallel()
	_, de := key(t, "de.asc")
	_, big8 := key(t, "big8.asc")
	good := keysourcetest.Text(de)
	redirect := func(to string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) }
	}
	for _, test := range []struct {
		name string
		dana http.HandlerFunc
		want string // The error, or empty for the key.
	}{
		{"the key", good, ""},
		{"not found", http.NotFound, "status 404"},
		{"redirect within the host", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery == "" {
				redirect("/dana?again")(w, r)
				return
			}
			good(w, r)
		}, ""},
		{"redirect without end", redirect("/dana"), "redirects too often"},
		{"redirect to another host", redirect("https://news.example.org/dana"), "redirects to another host"},
		{"redirect away from HTTPS", func(w http.ResponseWriter, r *http.Request) { redirect("http://"+r.Host+"/dana")(w, r) }, "away from HTTPS"},
		{"nonsense", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>Moved</html>") }, "has no key"},
		{"damaged", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, string(de.Armor()[:200])) }, "its armor has no end"},
		{"too large", func(w http.ResponseWriter, r *http.Request) {
			good(w, r)
			_, _ = w.Write(make([]byte, 4<<20))
		}, "larger than 4 MiB"},
		{"cut short", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100000")
			good(w, r)
		}, "unexpected EOF"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fetcher := keysourcetest.Serve(t, map[string]http.HandlerFunc{
				keysource.ISC: keysourcetest.Text(big8, de), keysource.Dana: test.dana})
			answers := fetcher.Fetch(t.Context())
			if len(answers) != 2 || answers[0].Address != keysource.ISC || answers[1].Address != keysource.Dana {
				t.Fatalf("the answers are %+v", answers)
			}
			// An error of one source leaves the other.
			if answers[0].Err != nil || len(answers[0].Keys) != 2 {
				t.Errorf("the other source: %d keys, %v", len(answers[0].Keys), answers[0].Err)
			}
			answer := answers[1]
			if test.want == "" {
				if answer.Err != nil || len(answer.Keys) != 1 || answer.Keys[0].Fingerprint != de.Fingerprint {
					t.Errorf("%+v", answer)
				}
				return
			}
			if answer.Err == nil || len(answer.Keys) != 0 || !strings.Contains(answer.Err.Error(), test.want) ||
				!strings.HasPrefix(answer.Err.Error(), keysource.Dana+": ") {
				t.Errorf("%d keys, %v; want %q", len(answer.Keys), answer.Err, test.want)
			}
		})
	}
}

func TestFetchTakesOnlyKnownAddresses(t *testing.T) {
	t.Parallel()
	const elsewhere = "https://news.example.org/keys"
	_, de := key(t, "de.asc")
	fetcher := keysourcetest.Serve(t, map[string]http.HandlerFunc{keysource.Dana: keysourcetest.Text(de)})
	answers := fetcher.Fetch(t.Context(), elsewhere, keysource.Dana)
	if len(answers) != 2 || answers[0].Err == nil || answers[0].Address != elsewhere || answers[1].Err != nil {
		t.Errorf("the answers are %+v", answers)
	}
}

func TestFetchStopsInTime(t *testing.T) {
	t.Parallel()
	// The server sends a part and then nothing more.
	slow := func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "Wait")
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}
	fetcher := keysourcetest.Serve(t, map[string]http.HandlerFunc{keysource.Dana: slow})
	limited := fetcher
	limited.Timeout = 50 * time.Millisecond
	if err := limited.Fetch(t.Context(), keysource.Dana)[0].Err; err == nil || !strings.Contains(err.Error(), "no complete answer within 50ms") {
		t.Errorf("a slow server: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	if err := fetcher.Fetch(ctx, keysource.Dana)[0].Err; !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

func TestFetchChecksTheConnection(t *testing.T) {
	t.Parallel()
	_, de := key(t, "de.asc")
	asked := make(chan http.Header, 2)
	good := keysourcetest.Serve(t, map[string]http.HandlerFunc{keysource.Dana: func(w http.ResponseWriter, r *http.Request) {
		asked <- r.Header
		keysourcetest.Text(de)(w, r)
	}})
	unknown := good
	unknown.Roots = x509.NewCertPool()
	wrongName := good
	wrongName.Addresses = map[string]string{keysource.Dana: strings.Replace(good.Addresses[keysource.Dana], "127.0.0.1", "localhost", 1)}
	plain := good
	plain.Addresses = map[string]string{keysource.Dana: strings.Replace(good.Addresses[keysource.Dana], "https:", "http:", 1)}
	for name, test := range map[string]struct {
		fetcher keysource.Fetcher
		want    string
	}{
		"unknown authority": {unknown, "certificate"},
		"wrong name":        {wrongName, "certificate"},
		"without TLS":       {plain, "HTTPS only"},
	} {
		if err := test.fetcher.Fetch(t.Context(), keysource.Dana)[0].Err; err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v; want %q", name, err, test.want)
		}
	}
	if len(asked) != 0 {
		t.Error("the server got a request over a bad connection")
	}
	if answer := good.Fetch(t.Context(), keysource.Dana)[0]; answer.Err != nil {
		t.Fatal(answer.Err)
	}
	if header := <-asked; len(header) != 2 || header.Get("Connection") != "close" || header.Get("User-Agent") != "gonn" {
		t.Errorf("the request says %v", header)
	}
}

// Every address is one that a Fetcher without test settings may ask.
func TestTheKeysAreComplete(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, key := range keysource.Keys() {
		if key.Hierarchy == "" || key.UserID == "" || key.Bits == 0 || key.Algorithm == "" || !strings.HasPrefix(key.Address, "https://") {
			t.Errorf("incomplete: %+v", key)
		}
		if err := controlkeys.CheckPattern(key.Pattern); err != nil {
			t.Errorf("%s: %v", key.Hierarchy, err)
		}
		for _, once := range []string{key.File, key.Fingerprint, key.Hierarchy} {
			if seen[once] {
				t.Errorf("%s is there twice", once)
			}
			seen[once] = true
		}
	}
}
