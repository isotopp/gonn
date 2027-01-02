package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/disksync"
)

// fillHistory writes the entries into the article store it finds in the
// storage directory of a stopped site. A site with articles.pebble has a
// metadata.sqlite as well, for the control tables. A site of an older revision
// has only that.
func fillHistory(ctx context.Context, storage string, entries iter.Seq[entry]) error {
	store := filepath.Join(storage, articles.Dirname)
	if _, err := os.Stat(store); err == nil {
		return fillArticles(ctx, store, entries)
	}
	database := filepath.Join(storage, "metadata.sqlite")
	if _, err := os.Stat(database); err != nil {
		return fmt.Errorf("no article store: %w", err)
	}
	return fillSQLite(ctx, database, entries)
}

// fillers is how many entries are filed at once. They share commits, so more
// of them make the filling faster.
const fillers = 4096

// fillArticles files the entries through the store, in the order of their
// arrival but for the few that are in work at the same time. So its tables are
// those of a history that grew by filing, with the daemon's settings. Only the
// commits are larger than a feed makes them.
func fillArticles(ctx context.Context, path string, entries iter.Seq[entry]) error {
	store, err := articles.Open(ctx, path, articles.Options{BatchSize: fillers})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	next := make(chan entry, fillers)
	var filing sync.WaitGroup
	for range fillers {
		filing.Go(func() {
			for e := range next {
				if err := store.Remember(ctx, articles.History{MessageID: e.messageID, PostedAt: e.posted, ArrivedAt: e.arrived}); err != nil {
					cancel(fmt.Errorf("add %s to history: %w", e.messageID, err))
				}
			}
		})
	}
	for e := range entries {
		if ctx.Err() != nil {
			break
		}
		next <- e
	}
	close(next)
	filing.Wait()
	err = context.Cause(ctx)
	if err == nil {
		err = store.Sync(ctx)
	}
	if err == nil {
		err = settle(path)
	}
	return errors.Join(err, store.Close(context.WithoutCancel(ctx)))
}

// settle waits until the store no longer rewrites its tables: until its files
// and their sizes have not changed for a second. A measurement must not do the
// work that the filling left.
func settle(path string) error {
	files := func() (string, error) {
		entries, err := os.ReadDir(path)
		if err != nil {
			return "", err
		}
		var list strings.Builder
		for _, entry := range entries {
			if info, err := entry.Info(); err == nil {
				fmt.Fprintln(&list, entry.Name(), info.Size())
			}
		}
		return list.String(), nil
	}
	before, err := files()
	for err == nil {
		time.Sleep(time.Second)
		var after string
		if after, err = files(); after == before {
			break
		}
		before = after
	}
	return err
}

// fillSQLite adds the entries to the empty history table of a closed
// metadata database. It is one transaction without a log, with a cache that
// holds the whole database, about 3.5 GB for 10 million entries. The rows go
// through the table's own indexes one after another, so the pages are as
// full as those of a history that grew by filing.
//
// Only revisions up to 6f5e521 have that table. Their own binary made the
// database, so this needs to know nothing of it but the columns of one table.
func fillSQLite(ctx context.Context, path string, entries iter.Seq[entry]) error {
	uri := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{"_pragma": {
		"locking_mode(EXCLUSIVE)", "journal_mode(OFF)", "synchronous(OFF)", "cache_size(-4000000)",
	}}.Encode()}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	insert, err := tx.PrepareContext(ctx,
		"INSERT INTO history (message_id, posted_at, posted_ns, arrived_at, arrived_ns) VALUES (?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer insert.Close()
	for e := range entries {
		// Without ctx, which would cost a goroutine for each row.
		if _, err := insert.Exec(e.messageID, e.posted.Unix(), e.posted.Nanosecond(),
			e.arrived.Unix(), e.arrived.Nanosecond()); err != nil {
			return fmt.Errorf("add %s to history: %w", e.messageID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	// A measurement must not start while the disk still writes this.
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	return disksync.File(file)
}
