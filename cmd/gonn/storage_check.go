package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gonn/internal/admissionstate"
	"gonn/internal/articles"
	"gonn/internal/metadata"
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

// checkStores checks the metadata database and the article store for gonn
// storage check, the second also if the first is damaged. Damage fails the
// store, as if filing had met it: admission stops until a restart, and the
// operator restores the store. If one of the checks fails, its error comes with
// the result of the other.
func (s *daemon) checkStores(ctx context.Context) (string, error) {
	var sound strings.Builder
	var failed []error
	for _, store := range []struct {
		title, name string
		check       func(context.Context) error
		damaged     error
	}{
		{"metadata database", admissionstate.MetadataStore, s.controls.QuickCheck, metadata.ErrDamaged},
		{"article store", admissionstate.ArticlesStore, s.articles.Check, articles.ErrDamaged},
	} {
		started := time.Now()
		err := store.check(ctx)
		switch {
		case err == nil:
			fmt.Fprintf(&sound, "%s ok, checked in %s\n", store.title, took(started))
		case errors.Is(err, store.damaged):
			s.state.StoreFailed(store.name, err)
			failed = append(failed, fmt.Errorf("%w; admission stopped until a restart", err))
		default:
			failed = append(failed, err)
		}
	}
	if len(failed) == 0 {
		return sound.String(), nil
	}
	if rest := strings.TrimSpace(sound.String()); rest != "" {
		failed = append(failed, errors.New(rest))
	}
	return "", errors.Join(failed...)
}

func took(started time.Time) time.Duration {
	return time.Since(started).Round(time.Millisecond)
}
