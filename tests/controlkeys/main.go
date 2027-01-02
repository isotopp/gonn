// Command controlkeys downloads the keys that come with gonn from where they
// are published. It is a step of making a release, run by `make control-keys`,
// and not part of the gonn binary.
//
// It writes all of the files or none. It takes only keys that have the
// fingerprint, algorithm and size in internal/keysource. It joins the published
// copy of a key with the one in its file, so an old copy takes nothing away, such
// as a revocation.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/isotopp/gonn/internal/keysource"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

func main() {
	directory := flag.String("directory", "internal/controlkeys/keys", "directory with the files")
	flag.Parse()
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := refresh(ctx, keysource.Fetcher{}, keysource.Keys(), *directory, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "controlkeys: %v\n", err)
		if !errors.Is(err, errHalfDone) {
			fmt.Fprintln(os.Stderr, "No file was changed.")
		}
		os.Exit(1)
	}
}

// refresh joins the published copies of the keys with those in the directory, and
// says on out what came of it.
func refresh(ctx context.Context, fetcher keysource.Fetcher, keys []keysource.Key, directory string, out io.Writer) error {
	published, err := collect(ctx, fetcher, keys, out)
	if err != nil {
		return err
	}
	var changes []change
	var revoked, report strings.Builder
	for i, key := range keys {
		c := change{path: filepath.Join(directory, key.File)}
		public, state := published[i], "new"
		c.old, err = os.ReadFile(c.path)
		if err == nil {
			public, state, err = join(key, c.old, public)
		} else if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", c.path, err)
		}
		if !strings.HasPrefix(state, unchanged) {
			c.next = public.Armor()
			changes = append(changes, c)
		}
		if public.Revoked {
			fmt.Fprintf(&revoked, "Look at this: the key for %s is revoked: %s\n", key.Hierarchy, describe(public))
		}
		fmt.Fprintf(&report, "%s: %s; %s\n", key.File, state, describe(public))
	}
	if err := write(changes); err != nil {
		return err
	}
	_, err = io.WriteString(out, revoked.String()+report.String())
	return err
}

// unchanged begins the state of a file that stays as it is.
const unchanged = "unchanged"

// join adds to the key in a file what its published copy has beside it, as
// `gonn group control key refresh` does for a site. The state says what is new.
func join(key keysource.Key, file []byte, published pgpcontrol.Key) (joined pgpcontrol.Key, state string, err error) {
	// The file may have what the published copy lacks, so it is not replaced unread.
	old, err := pgpcontrol.ParseKeyFile(file)
	if err != nil {
		return joined, "", fmt.Errorf("it cannot be read; put it back with git: %w", err)
	}
	if !key.Is(old) { // The entry in keysource is new.
		return published, "changed, the file had another key, " + old.Fingerprint, nil
	}
	if joined, err = old.Join(published); err != nil {
		return joined, "", fmt.Errorf("the published copy cannot be joined with it: %w", err)
	}
	all, err := published.Join(old)
	if err != nil {
		return joined, "", fmt.Errorf("it cannot be joined with the published copy: %w", err)
	}
	more, less := !bytes.Equal(joined.Data, old.Data), !bytes.Equal(all.Data, published.Data)
	switch {
	case more && less:
		state = "changed, the published copy has more, but lacks a part of it"
	case more:
		state = "changed, the published copy has more"
	case less:
		state = unchanged + ", the published copy lacks a part of it"
	default:
		state = unchanged
	}
	return joined, state, nil
}

// collect fetches the keys, in their order. Its error has all that is wrong, so
// that one run is enough to see it.
func collect(ctx context.Context, fetcher keysource.Fetcher, keys []keysource.Key, out io.Writer) ([]pgpcontrol.Key, error) {
	answers := map[string]keysource.Answer{}
	var problems []error
	for _, answer := range fetcher.Fetch(ctx) {
		answers[answer.Address] = answer
		if answer.Err != nil {
			problems = append(problems, answer.Err)
		}
	}
	var published []pgpcontrol.Key
	for _, key := range keys {
		answer := answers[key.Address]
		if answer.Err != nil {
			continue
		}
		public, found, others := key.Find(answer.Keys)
		if !found {
			problems = append(problems, notThere(key, answer, others))
			continue
		}
		// gonn would not start a new site with such a key.
		if err := public.Unusable(); err != nil {
			problems = append(problems, fmt.Errorf("%s has key %s for %s, but gonn cannot use it: %w", key.Address, key.Fingerprint, key.Hierarchy, err))
			continue
		}
		// A hierarchy that prepares a change may publish both.
		for _, other := range others {
			fmt.Fprintf(out, "Look at this: %s also has another key for %s: %s\n", key.Address, key.Hierarchy, describe(other))
		}
		published = append(published, public)
	}
	return published, errors.Join(problems...)
}

func notThere(key keysource.Key, answer keysource.Answer, others []pgpcontrol.Key) error {
	var text strings.Builder
	fmt.Fprintf(&text, "%s has no key %s, %s %d, for %s.", key.Address, key.Fingerprint, key.Algorithm, key.Bits, key.Hierarchy)
	if len(others) == 0 {
		fmt.Fprintf(&text, " Find out from the hierarchy what became of it.")
	} else {
		fmt.Fprintf(&text, " Instead it has:")
		for _, other := range others {
			fmt.Fprintf(&text, "\n  %s", describe(other))
		}
		fmt.Fprintf(&text, "\nAsk the hierarchy whether that is its new key. If so, enter it in internal/keysource/keysource.go.")
	}
	for _, refused := range answer.Refused {
		fmt.Fprintf(&text, "\nThe key may be in a part that gonn cannot read: %v", refused)
	}
	return errors.New(text.String())
}

func describe(key pgpcontrol.Key) string {
	return fmt.Sprintf("%s, %s, created %s: %s", key.Fingerprint, key.Type, key.Created.Format("2006-01-02"), strings.Join(key.UserIDs, ", "))
}

// change is a file to write. A nil old means that it does not exist.
type change struct {
	path      string
	old, next []byte
}

var errHalfDone = errors.New("some files are new and could not be put back; git shows which")

// write makes the changes, or puts back what it has replaced. The new files are
// complete before the first is replaced.
func write(changes []change) (err error) {
	const suffix = ".new" // Go does not embed these.
	defer func() {
		for _, c := range changes {
			_ = os.Remove(c.path + suffix)
		}
	}()
	for _, c := range changes {
		if err := os.WriteFile(c.path+suffix, c.next, 0o644); err != nil {
			return err
		}
	}
	for i, c := range changes {
		if err := os.Rename(c.path+suffix, c.path); err != nil {
			if undone := restore(changes[:i]); undone != nil {
				return errors.Join(err, errHalfDone, undone)
			}
			return err
		}
	}
	return nil
}

func restore(changes []change) error {
	var problems []error
	for _, c := range changes {
		if c.old == nil {
			problems = append(problems, os.Remove(c.path))
		} else {
			problems = append(problems, os.WriteFile(c.path, c.old, 0o644))
		}
	}
	return errors.Join(problems...)
}
