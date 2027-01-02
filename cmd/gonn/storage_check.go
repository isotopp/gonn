package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/metadata"
)

// checkMetadataAtStart runs the metadata database's integrity check
// (metadata.check-at-start) and logs how long it took. A damaged database
// stops the start; the file stays as it is, for the operator to restore.
func checkMetadataAtStart(ctx context.Context, controls *metadata.Store) error {
	started := time.Now()
	if err := controls.QuickCheck(ctx); err != nil {
		return err
	}
	slog.Info("metadata database checked", "took", took(started))
	return nil
}

// checkArticlesAtStart does the same for the article store. It runs before the
// store is opened, because opening changes the files.
func checkArticlesAtStart(ctx context.Context, path string, options articles.Options) error {
	started := time.Now()
	if err := articles.Verify(ctx, path, options); err != nil {
		return err
	}
	slog.Info("article store checked", "took", took(started))
	return nil
}

// storeCheck is the check of one store. Damage makes its error wrap damaged.
type storeCheck struct {
	title, name string
	check       func(context.Context) error
	damaged     error
}

// checkStores checks the metadata database and the article store for gonn
// storage check.
func (s *daemon) checkStores(ctx context.Context) (string, error) {
	return s.checkEach(ctx, []storeCheck{
		{"metadata database", admissionstate.MetadataStore, s.controls.QuickCheck, metadata.ErrDamaged},
		{"article store", admissionstate.ArticlesStore, s.articles.Check, articles.ErrDamaged},
	})
}

// checkEach checks one store after the other, the second also if the first is
// damaged. Damage fails the store, as if filing had met it: admission stops
// until a restart, and the operator restores the store. If one of the checks
// fails, its error, a *checkFailure, comes with the result of the other.
func (s *daemon) checkEach(ctx context.Context, stores []storeCheck) (string, error) {
	var sound strings.Builder
	var failed []error
	var words []string
	damage := false
	for _, store := range stores {
		started := time.Now()
		err := store.check(ctx)
		switch {
		case err == nil:
			fmt.Fprintf(&sound, "%s ok, checked in %s\n", store.title, took(started))
			words = append(words, fmt.Sprintf("The %s is sound.", store.title))
		case errors.Is(err, store.damaged):
			s.state.StoreFailed(store.name, err)
			damage = true
			failed = append(failed, fmt.Errorf("%w; admission stopped until a restart", err))
			words = append(words, fmt.Sprintf("The %s is damaged, so gonn takes no articles and no posts any more. "+
				"Restore it from a backup before you start gonn again. The log says what is damaged.", store.title))
		default:
			failed = append(failed, err)
			words = append(words, fmt.Sprintf("The %s could not be checked to the end. The log has the reason.", store.title))
		}
	}
	for i, err := range failed {
		if damage && errors.Is(err, context.Canceled) {
			// What was found counts, and not that somebody stopped the rest.
			failed[i] = errors.New(err.Error())
		}
	}
	if len(failed) == 0 {
		return sound.String(), nil
	}
	if rest := strings.TrimSpace(sound.String()); rest != "" {
		failed = append(failed, errors.New(rest))
	}
	return "", &checkFailure{errors.Join(failed...), strings.Join(words, " ")}
}

// checkFailure is why gonn storage check failed. The command shows the error, which
// names files and pages, and the web the words.
type checkFailure struct {
	error
	words string
}

func (f *checkFailure) Unwrap() error { return f.error }

func took(started time.Time) time.Duration {
	return time.Since(started).Round(time.Millisecond)
}
