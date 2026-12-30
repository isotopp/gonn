package pgpcontrol

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestCompareWithGnuPG runs both checks over the messages of the archive of the
// ISC in the directory GONN_COMPARE: files *.gz, and PGPKEYS with the keys.
func TestCompareWithGnuPG(t *testing.T) {
	dir := os.Getenv("GONN_COMPARE")
	if dir == "" {
		t.Skip("GONN_COMPARE is not set")
	}
	program := realProgram(t)
	keys := compareKeys(t, dir)
	var ring []byte
	for _, key := range keys {
		ring = append(ring, key.Data...)
	}
	keyring := filepath.Join(t.TempDir(), "keys.gpg")
	if err := os.WriteFile(keyring, ring, 0o600); err != nil {
		t.Fatal(err)
	}
	states, err := program.KeyStates(t.Context(), keyring)
	if err != nil {
		t.Fatal(err)
	}
	revoked, ends := 0, 0
	for _, key := range keys {
		state, there := states[key.Fingerprint]
		if key.Revoked {
			revoked++
		}
		if !key.Expires.IsZero() {
			ends++
		}
		if !there || state.Revoked != key.Revoked || !state.Expires.Equal(key.Expires) {
			fmt.Printf("KEY %s %s %v: gonn revoked %v ends %s; GnuPG %v %+v\n", key.Fingerprint, key.Type, key.UserIDs, key.Revoked, key.Expires, there, state)
		}
	}
	fmt.Printf("keys %d, revoked %d, with an end %d\n", len(keys), revoked, ends)

	type job struct {
		what, from string
		raw        []byte
	}
	jobs := make(chan job)
	var mu sync.Mutex
	counts, examples := map[string]int{}, map[string][]string{}
	var wait sync.WaitGroup
	for range runtime.NumCPU() * 2 {
		wait.Go(func() {
			for job := range jobs {
				old, ours := program.Check(t.Context(), keyring, job.raw), Check(keys, job.raw, time.Now())
				kind := fmt.Sprintf("%-9s GnuPG %-18s gonn %-18s", job.what, old.Outcome, ours.Outcome)
				differ := old.Outcome != ours.Outcome || old.Fingerprint != ours.Fingerprint || !old.SignedAt.Equal(ours.SignedAt) || old.KeyExpired != ours.KeyExpired
				if differ {
					kind = "DIFFERENT " + kind + " " + old.Reason + " | " + ours.Reason
				}
				mu.Lock()
				counts[kind]++
				if differ && len(examples[kind]) < 3 {
					examples[kind] = append(examples[kind], job.from)
					if save := os.Getenv("GONN_COMPARE_SAVE"); save != "" {
						_ = os.WriteFile(filepath.Join(save, fmt.Sprintf("%x-%d", len(counts), len(examples[kind]))), job.raw, 0o600)
					}
				}
				mu.Unlock()
			}
		})
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.gz"))
	seen := map[string]bool{}
	n := 0
	for _, file := range files {
		for _, raw := range archived(t, file) {
			sig := readFields(string(raw[:max(0, bytes.Index(raw, []byte("\r\n\r\n")))]))["x-pgp-sig"].value
			if sig == "" || seen[sig] {
				continue
			}
			seen[sig] = true
			n++
			from := filepath.Base(file) + " " + strings.Fields(sig + " x x x")[2][:min(20, len(strings.Fields(sig + " x x x")[2]))]
			jobs <- job{"original", from, raw}
			jobs <- job{"trimmed", from, bytes.TrimSuffix(raw, []byte("\r\n"))}
			if n%4 == 0 {
				body := bytes.Clone(raw)
				if at := bytes.LastIndexFunc(body, func(r rune) bool { return r >= 'a' && r < 'z' }); at > 0 {
					body[at]++
				}
				jobs <- job{"body", from, body}
				jobs <- job{"control", from, bytes.Replace(raw, []byte("\nControl: "), []byte("\nControl: x"), 1)}
				jobs <- job{"signature", from, flipSignature(raw, n)}
			}
		}
	}
	close(jobs)
	wait.Wait()
	fmt.Printf("messages with different signatures %d\n", n)
	for _, kind := range slices.Sorted(func(yield func(string) bool) {
		for kind := range counts {
			if !yield(kind) {
				return
			}
		}
	}) {
		fmt.Printf("%6d %s %v\n", counts[kind], kind, examples[kind])
	}
}

// flipSignature changes one bit in the packet of the signature.
func flipSignature(raw []byte, n int) []byte {
	head, body, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	value := readFields(string(head))["x-pgp-sig"].value
	parts := strings.Fields(value)
	if len(parts) < 4 {
		return raw
	}
	data, err := base64.StdEncoding.DecodeString(strings.Join(parts[2:len(parts)-1], ""))
	if err != nil || len(data) == 0 {
		return raw
	}
	data[(n*7)%len(data)] ^= 1 << (n / 4 % 8)
	at := bytes.Index(head, []byte("\r\nX-PGP-Sig:"))
	if at < 0 {
		return raw
	}
	end := at + 2
	for {
		next := bytes.Index(head[end:], []byte("\r\n"))
		if next < 0 {
			end = len(head)
			break
		}
		end += next + 2
		if end >= len(head) || head[end] != ' ' && head[end] != '\t' {
			end -= 2
			break
		}
	}
	made := signedWith(data)
	from := bytes.Index(made, []byte("Sender\r\n\t")) + len("Sender")
	to := bytes.Index(made, []byte("\r\n\r\n"))
	return slices.Concat(head[:at], []byte("\r\nX-PGP-Sig: "+parts[0]+" "+parts[1]), made[from:to], head[end:], []byte("\r\n\r\n"), body)
}

func compareKeys(t *testing.T, dir string) (keys []Key) {
	text := strings.ReplaceAll(string(must(os.ReadFile(filepath.Join(dir, "PGPKEYS")))), "\r", "")
	seen := map[string]bool{}
	add := func(data []byte, err error) {
		if err != nil {
			fmt.Println("BLOCK", err)
			return
		}
		ring, err := ParseKeyring(data)
		if err != nil {
			fmt.Println("BLOCK", err)
			return
		}
		for _, key := range ring {
			if !seen[key.Fingerprint] {
				seen[key.Fingerprint] = true
				keys = append(keys, key)
			}
		}
	}
	for _, block := range strings.Split(text, armorBegin+publicKey)[1:] {
		add(dearmor([]byte(armorBegin + publicKey + block)))
	}
	return keys
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

// archived returns the articles in a file of the archive, with CRLF.
func archived(t *testing.T, file string) (articles [][]byte) {
	reader, err := gzip.NewReader(bytes.NewReader(must(os.ReadFile(file))))
	if err != nil {
		return nil
	}
	data, _ := io.ReadAll(reader)
	for _, one := range bytes.Split(append([]byte("\n"), data...), []byte("\nFrom ")) {
		_, one, ok := bytes.Cut(one, []byte("\n"))
		if !ok || bytes.Contains(one, []byte("\r")) {
			continue
		}
		articles = append(articles, bytes.ReplaceAll(append(bytes.Clone(one), '\n'), []byte("\n"), []byte("\r\n")))
	}
	return articles
}
