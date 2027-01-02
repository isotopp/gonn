package userdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"

	_ "modernc.org/sqlite"

	"github.com/isotopp/gonn/internal/disksync"
)

// schemaVersion is the user_version of a user database.
const schemaVersion = 2

const schema = `
CREATE TABLE subscriptions (
	name     TEXT PRIMARY KEY,
	position INTEGER NOT NULL
) STRICT;

-- What .newsrc holds. Ranges of one group never overlap or touch.
CREATE TABLE read_ranges (
	name  TEXT    NOT NULL,
	first INTEGER NOT NULL,
	last  INTEGER NOT NULL CHECK (last >= first),
	PRIMARY KEY (name, first)
) STRICT, WITHOUT ROWID;

CREATE TABLE marks (
	name   TEXT    NOT NULL,
	number INTEGER NOT NULL,
	state  TEXT    NOT NULL CHECK (state IN ('selected', 'later')),
	since  INTEGER NOT NULL,
	PRIMARY KEY (name, number)
) STRICT, WITHOUT ROWID;

-- A rule that another device still shows must not become another one, so no
-- ID is used again.
CREATE TABLE rules (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	effect  TEXT NOT NULL CHECK (effect IN ('select', 'hide')),
	field   TEXT NOT NULL CHECK (field IN ('thread', 'subject', 'author')),
	value   TEXT NOT NULL,
	groups  TEXT NOT NULL,          -- pattern, '*' for all
	expires INTEGER                 -- NULL: permanent
) STRICT;

-- What the user posted, over any interface, in the order of posting.
CREATE TABLE own_posts (
	position   INTEGER PRIMARY KEY,
	message_id TEXT NOT NULL UNIQUE
) STRICT;

CREATE TABLE sessions (
	secret_hash BLOB PRIMARY KEY,
	password    BLOB NOT NULL,      -- mark of the password it was made with
	created     INTEGER NOT NULL,
	last_used   INTEGER NOT NULL
) STRICT;

CREATE TABLE settings (
	name  TEXT PRIMARY KEY,
	value TEXT NOT NULL             -- JSON
) STRICT;

-- Posts over the web, to recognise one that is sent again.
CREATE TABLE sent_posts (
	message_id TEXT PRIMARY KEY,
	content    BLOB    NOT NULL,    -- SHA-256 of what the user sent
	state      TEXT    NOT NULL CHECK (state IN ('filing', 'mailing', 'filed', 'mailed', 'unconfirmed')),
	changed    INTEGER NOT NULL
) STRICT;
CREATE INDEX sent_posts_by_change ON sent_posts (changed);
`

// openFile opens the user database at path. Only with create does it make a
// missing file and its directory; otherwise the error is fs.ErrNotExist.
func openFile(path string, create bool) (*sql.DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	flags := os.O_RDWR
	if create {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		flags |= os.O_CREATE
	}
	file, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}

	uri := url.URL{Scheme: "file", Path: path}
	params := uri.Query()
	// SQLite never creates the file, so a connection opened again later
	// cannot bring a removed database back.
	params.Add("mode", "rw")
	params.Add("_pragma", "busy_timeout(1000)")
	params.Add("_pragma", disksync.Synchronous)
	params.Add("_pragma", "temp_store(MEMORY)")
	if runtime.GOOS == "darwin" {
		// Plain fsync does not reach stable storage there, and a checkpoint
		// out of order could damage the file in a power loss.
		params.Add("_pragma", "fullfsync(ON)")
		params.Add("_pragma", "checkpoint_fullfsync(ON)")
	}
	uri.RawQuery = params.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	// One connection, so transactions of one user take turns and never meet
	// a busy database.
	db.SetMaxOpenConns(1)
	// The opening is not the first borrower's alone, so its context does not
	// end it. busy_timeout bounds it.
	if err := openSchema(context.Background(), db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// openSchema creates the tables in an empty database and checks the version
// of any other. It writes nothing to a file it refuses.
func openSchema(ctx context.Context, db *sql.DB) error {
	var version, objects int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&objects); err != nil {
		return err
	}
	switch {
	case version == 0 && objects > 0:
		return errors.New("not a gonn user database")
	case version != 0 && version != schemaVersion:
		return fmt.Errorf("unsupported user database version %d", version)
	}

	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("could not enable WAL journal mode; SQLite reported %q", mode)
	}
	if version == schemaVersion {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}
