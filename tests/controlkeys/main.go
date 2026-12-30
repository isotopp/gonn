// Command controlkeys downloads the keys that come with gonn from where they
// are published. It is a step of making a release, run by `make control-keys`,
// and not part of the gonn binary.
//
// It writes all of the files or none. It takes only keys that have the
// fingerprint, algorithm and size in internal/keysource.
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

	"gonn/internal/keysource"
	"gonn/internal/pgpcontrol"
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
	if err := refresh(ctx, keysource.Fetcher{}, *directory, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "controlkeys: %v\n", err)
		if !errors.Is(err, errHalfDone) {
			fmt.Fprintln(os.Stderr, "No file was changed.")
		}
		os.Exit(1)
	}
}

// refresh writes the published copies of the keys to the directory, and says on
// out what is new.
func refresh(ctx context.Context, fetcher keysource.Fetcher, directory string, out io.Writer) error {
	published, err := collect(ctx, fetcher, out)
	if err != nil {
		return err
	}
	var changes []change
	var report strings.Builder
	for i, key := range keysource.Keys() {
		c := change{path: filepath.Join(directory, key.File), next: published[i].Armor()}
		state := "unchanged"
		c.old, err = os.ReadFile(c.path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			state = "new"
		case err != nil:
			return err
		case !bytes.Equal(c.old, c.next):
			state = "changed"
		}
		if state != "unchanged" {
			changes = append(changes, c)
		}
		fmt.Fprintf(&report, "%s: %s, %s\n", key.File, state, describe(published[i]))
	}
	if err := write(changes); err != nil {
		return err
	}
	_, err = io.WriteString(out, report.String())
	return err
}

// collect fetches the keys, in the order of keysource.Keys. Its error has all
// that is wrong, so that one run is enough to see it.
func collect(ctx context.Context, fetcher keysource.Fetcher, out io.Writer) ([]pgpcontrol.Key, error) {
	answers := map[string]keysource.Answer{}
	var problems []error
	for _, answer := range fetcher.Fetch(ctx) {
		answers[answer.Address] = answer
		if answer.Err != nil {
			problems = append(problems, answer.Err)
		}
	}
	var published []pgpcontrol.Key
	for _, key := range keysource.Keys() {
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
		if public.Revoked {
			fmt.Fprintf(out, "Look at this: the key for %s is revoked: %s\n", key.Hierarchy, describe(public))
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
