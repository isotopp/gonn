package main

import (
	"context"
	"database/sql"
	"fmt"
	"iter"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"gonn/internal/disksync"
)

// fillHistory writes the entries into the article store it finds in the
// storage directory of a stopped site. A new kind of store gets a branch
// here, ahead of SQLite's if such a site keeps a metadata.sqlite as well.
func fillHistory(ctx context.Context, storage string, entries iter.Seq[entry]) error {
	database := filepath.Join(storage, "metadata.sqlite")
	if _, err := os.Stat(database); err != nil {
		return fmt.Errorf("no article store: %w", err)
	}
	return fillSQLite(ctx, database, entries)
}

// fillSQLite adds the entries to the empty history table of a closed
// metadata database. It is one transaction without a log, with a cache that
// holds the whole database, about 3.5 GB for 10 million entries. The rows go
// through the table's own indexes one after another, so the pages are as
// full as those of a history that grew by filing.
//
// It writes the SQL itself rather than use internal/metadata, so that it can
// still fill the stores of older revisions when that package has changed.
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
