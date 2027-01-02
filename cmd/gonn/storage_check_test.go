package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/metadata"
)

// What each end of the check says: to the command with all that is known, and to the
// browser without the names of files.
func TestTheEndsOfAStorageCheck(t *testing.T) {
	captureLog(t)
	damage := fmt.Errorf("check article store %q: %w: 000018.sst", "/srv/gonn", articles.ErrDamaged)
	for name, c := range map[string]struct {
		metadata, articles error
		failure, words     string // Empty if both are sound.
		state              admissionstate.State
		cancelled          bool
	}{
		"both sound": {},
		"damage": {
			articles: damage, state: admissionstate.Failed,
			failure: damage.Error() + "; admission stopped until a restart\nmetadata database ok, checked in 0s",
			words: "The metadata database is sound. The article store is damaged, so gonn takes no articles and no posts any more. " +
				"Restore it from a backup before you start gonn again. The log says what is damaged.",
		},
		"the disk fails": {
			metadata: io.ErrUnexpectedEOF,
			failure:  "unexpected EOF\narticle store ok, checked in 0s",
			words:    "The metadata database could not be checked to the end. The log has the reason. The article store is sound.",
		},
		"stopped": {
			metadata: context.Canceled, articles: context.Canceled, cancelled: true,
			failure: "context canceled\ncontext canceled",
			words:   "The metadata database could not be checked to the end. The log has the reason. The article store could not be checked to the end. The log has the reason.",
		},
		// The job must not only say that it was stopped.
		"stopped after damage": {
			metadata: fmt.Errorf("page 3: %w", metadata.ErrDamaged), articles: context.Canceled, state: admissionstate.Failed,
			failure: "page 3: database disk image is malformed; admission stopped until a restart\ncontext canceled",
			words: "The metadata database is damaged, so gonn takes no articles and no posts any more. " +
				"Restore it from a backup before you start gonn again. The log says what is damaged. " +
				"The article store could not be checked to the end. The log has the reason.",
		},
	} {
		s := &daemon{state: admissionstate.New(nil)}
		_, err := s.checkEach(t.Context(), []storeCheck{
			{"metadata database", admissionstate.MetadataStore, func(context.Context) error { return c.metadata }, metadata.ErrDamaged},
			{"article store", admissionstate.ArticlesStore, func(context.Context) error { return c.articles }, articles.ErrDamaged},
		})
		if err == nil {
			if c.failure != "" {
				t.Errorf("%s: no error", name)
			}
			continue
		}
		if err.Error() != c.failure {
			t.Errorf("%s: the command says %q; want %q", name, err, c.failure)
		}
		if words := wordsForWeb("storage.check", err); words != c.words {
			t.Errorf("%s: the web says %q; want %q", name, words, c.words)
		}
		if errors.Is(err, context.Canceled) != c.cancelled {
			t.Errorf("%s: is it an end of the context: %v", name, !c.cancelled)
		}
		if state := s.state.State(); state != c.state {
			t.Errorf("%s: gonn is %v; want %v", name, state, c.state)
		}
	}
}

// Expiry goes on after an error, so it says what it did, in the browser too. The cause
// is for the log.
func TestAnExpiryThatStoppedEarly(t *testing.T) {
	t.Parallel()
	done := admission.ExpiryResult{Bodies: 3, Weeks: 1}
	const did = "expiry incomplete (cleared 3 body references, 1 weeks of history, 0 queued deliveries, and 0 ownership records)"
	for _, c := range []struct {
		cause error
		words string
	}{
		{io.ErrShortWrite, did},
		{errors.New("article store failed: expiry skips its writes until a restart"), did + ": article store failed: expiry skips its writes until a restart"},
	} {
		err := expiryIncomplete(done, c.cause)
		if err.Error() != did+": "+c.cause.Error() {
			t.Errorf("the command says %q", err)
		}
		if words := wordsForWeb("operator.expire", err); words != c.words {
			t.Errorf("the web says %q; want %q", words, c.words)
		}
	}
	if err := expiryIncomplete(done, fmt.Errorf("prune: %w", context.Canceled)); !errors.Is(err, context.Canceled) {
		t.Errorf("a stop is not seen as one: %v", err)
	}
}
