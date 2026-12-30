package metadata

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

// schemaVersion is the version of schema. Open migrates a file with an older
// one down to oldestSchema. Up to version 14 the file also held the articles,
// which package articles keeps now. There is no migration from those versions,
// so Open refuses them.
const (
	schemaVersion = oldestSchema + len(migrations)
	oldestSchema  = 15
)

// migrations has the steps from oldestSchema on. Each brings a file to the next
// version, so a new step goes at the end.
var migrations = [...]string{addSignatures, addUnknownGroups, addSpam, addJournal, addSpamDropped, addPendingTotals, addJournalKinds}

// addSignatures brings a file from version 15 to 16. The entries that it has
// were never checked, and nobody knows when an applied message was signed,
// which the defaults say.
const addSignatures = `
ALTER TABLE pending_controls ADD COLUMN signature TEXT NOT NULL DEFAULT '';
ALTER TABLE pending_controls ADD COLUMN signature_rank INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pending_controls ADD COLUMN signature_key TEXT NOT NULL DEFAULT '';
ALTER TABLE pending_controls ADD COLUMN signature_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE pending_controls ADD COLUMN signed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE applied_checkgroups ADD COLUMN signed INTEGER NOT NULL DEFAULT 0;
` + appliedGroupControls

// addUnknownGroups brings a file from version 16 to 17. The entries that wait
// already keep their places in a full list.
const addUnknownGroups = `
ALTER TABLE pending_controls ADD COLUMN yields INTEGER NOT NULL DEFAULT 0;
DROP INDEX pending_controls_by_received;
CREATE INDEX pending_controls_by_yields ON pending_controls (yields, id);

CREATE TABLE unknown_groups (
	name       TEXT PRIMARY KEY COLLATE BINARY,
	articles   INTEGER NOT NULL,
	approved   INTEGER NOT NULL,
	first      INTEGER NOT NULL,
	last       INTEGER NOT NULL,
	authors    BLOB NOT NULL,
	peers      TEXT NOT NULL,
	subject    TEXT NOT NULL,
	message_id TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE unknown_groups_key (
	id  INTEGER PRIMARY KEY CHECK (id = 1),
	key BLOB NOT NULL
);
`

// addSpam brings a file from version 17 to 18: what the spam filter keeps.
const addSpam = addSpamRuleHits + addSpamCounts + addSpamHits + addSpamHours

const addSpamRuleHits = `
CREATE TABLE spam_rule_hits (
	name  TEXT PRIMARY KEY COLLATE BINARY,
	finds TEXT NOT NULL,
	hits  INTEGER NOT NULL,
	last  INTEGER NOT NULL
) WITHOUT ROWID;
`

// spam_hits is the list of hits. id is the place of a hit in the order in which
// they came, and nth its number among those with the same key.
const addSpamHits = `
CREATE TABLE spam_hits (
	id         INTEGER PRIMARY KEY,
	at         INTEGER NOT NULL,
	message_id TEXT NOT NULL,
	check_name TEXT NOT NULL,
	rule       TEXT NOT NULL,
	key        BLOB NOT NULL,
	nth        INTEGER NOT NULL,
	hit_count  INTEGER NOT NULL,
	hit_limit  INTEGER NOT NULL,
	action     TEXT NOT NULL,
	result     TEXT NOT NULL,
	peer       TEXT NOT NULL,
	account    TEXT NOT NULL
);
`

// spam_hours has the hits of a check in each hour of the last week.
const addSpamHours = `
CREATE TABLE spam_hours (
	check_name TEXT NOT NULL COLLATE BINARY,
	hour       INTEGER NOT NULL,
	hits       INTEGER NOT NULL,
	PRIMARY KEY (check_name, hour)
) WITHOUT ROWID;
`

const addSpamCounts = `
CREATE TABLE spam_counts (
	check_name TEXT NOT NULL COLLATE BINARY,
	part       INTEGER NOT NULL,
	counts     BLOB NOT NULL,
	PRIMARY KEY (check_name, part)
) WITHOUT ROWID;

CREATE TABLE spam_counts_key (
	id  INTEGER PRIMARY KEY CHECK (id = 1),
	key BLOB NOT NULL
);
`

// addJournal brings a file from version 18 to 19.
const addJournal = `
CREATE TABLE journal (
	id          INTEGER PRIMARY KEY,
	at          INTEGER NOT NULL,
	by          TEXT NOT NULL,
	action      TEXT NOT NULL,
	about       TEXT NOT NULL,
	about_count INTEGER NOT NULL,
	details     TEXT NOT NULL,
	error       TEXT NOT NULL
);
`

// addSpamDropped brings a file from version 19 to 20. It is not known which of the hits
// that are there dropped an article, so for a week they count as reported.
const addSpamDropped = `
ALTER TABLE spam_hours ADD COLUMN dropped INTEGER NOT NULL DEFAULT 0;
`

// addPendingTotals brings a file from version 20 to 21. The triggers keep the totals in
// the transaction of each change, so they are right after a crash too. The index has the
// checkgroups in the order in which they go from a full list.
const addPendingTotals = `
CREATE TABLE pending_totals (
	yields  INTEGER PRIMARY KEY,
	entries INTEGER NOT NULL,
	bytes   INTEGER NOT NULL
);
INSERT INTO pending_totals SELECT yields, count(*), sum(groups_size) FROM pending_controls GROUP BY yields;

CREATE TRIGGER pending_controls_added AFTER INSERT ON pending_controls BEGIN
	INSERT INTO pending_totals VALUES (new.yields, 1, new.groups_size)
	ON CONFLICT (yields) DO UPDATE SET entries = entries + 1, bytes = bytes + excluded.bytes;
END;
CREATE TRIGGER pending_controls_removed AFTER DELETE ON pending_controls BEGIN
	UPDATE pending_totals SET entries = entries - 1, bytes = bytes - old.groups_size WHERE yields = old.yields;
END;
CREATE TRIGGER pending_controls_changed AFTER UPDATE OF yields, groups_size ON pending_controls BEGIN
	UPDATE pending_totals SET entries = entries - 1, bytes = bytes - old.groups_size WHERE yields = old.yields;
	INSERT INTO pending_totals VALUES (new.yields, 1, new.groups_size)
	ON CONFLICT (yields) DO UPDATE SET entries = entries + 1, bytes = bytes + excluded.bytes;
END;

CREATE INDEX pending_checkgroups_by_yields ON pending_controls (yields, id) WHERE groups_size > 0;
`

// addJournalKinds brings a file from version 21 to 22. All entries that it has are changes.
const addJournalKinds = `
ALTER TABLE journal ADD COLUMN kind TEXT NOT NULL DEFAULT 'change';
ALTER TABLE journal ADD COLUMN user TEXT NOT NULL DEFAULT '';
ALTER TABLE journal ADD COLUMN service TEXT NOT NULL DEFAULT '';
ALTER TABLE journal ADD COLUMN address TEXT NOT NULL DEFAULT '';
ALTER TABLE journal ADD COLUMN old TEXT NOT NULL DEFAULT '';
ALTER TABLE journal ADD COLUMN new TEXT NOT NULL DEFAULT '';
ALTER TABLE journal ADD COLUMN count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE journal ADD COLUMN until INTEGER NOT NULL DEFAULT 0;
CREATE INDEX journal_by_kind ON journal (kind, id);
`

// schema is the whole database.
//
// A pending control is a control message that waits for the operator's
// review. kind is the control command and scope what it applies to: the group
// of a newgroup or rmgroup, or the hierarchies of a checkgroups. One entry is
// pending per (kind, scope). received orders the list, oldest first.
// description is the one a newgroup brings, empty without one. The other
// columns are what a checkgroups proposes: serial is its serial number in
// decimal digits, as many as it has (RFC 5537 section 5.2.3), or NULL without
// one. groups is NULL for
// other kinds; for a checkgroups it lists one group per line, its name
// followed by " moderated" for a moderated group, and by a TAB and the
// description if it has one. groups_size is the length of groups,
// scope and serial in bytes.
//
// signature is the state that the check of the signature gave, empty for an
// entry that was not checked. signature_rank is its worth: a control never
// replaces one with a higher rank. signature_key is the fingerprint of the
// key, if the signature is good, and signature_reason what else the operator
// should know. signed is when such a message was signed.
//
// yields says how readily an entry goes when the list is full, 0 for never
// (PendingControl.Yields). pending_totals has the number of the entries for each value of
// it, and the sum of their groups_size. In pending_controls that column comes after the
// long ones, so to add it up, SQLite would read nearly all of the table.
//
// posted is the article's Date. All times are in Unix nanoseconds, and 0 if
// they are not known.
//
// group_creations has the creation time and creator of each carried group,
// for NEWGROUPS and LIST ACTIVE.TIMES (RFC 3977 sections 7.3 and 7.6.4).
// created is in Unix nanoseconds. The group file remains the catalogue; the
// daemon reconciles this table with it at start.
//
// applied_checkgroups has the serial of the last checkgroups applied for each
// scope (RFC 5537 section 5.2.3), and when the newest one was signed. serial
// is empty and signed 0 if there was none. applied_group_controls has when the
// newest newgroup or rmgroup applied for a group was signed. So a message that
// is sent again changes nothing.
//
// unknown_groups has the groups that articles named and the site does not carry
// (package unknowngroups). authors holds hashes of 4 bytes each, made with the
// key in unknown_groups_key, and never a name or an address. The key is here so
// that a backup has it with the hashes: with another key, every author would
// count again. peers is a JSON array of names.
//
// spam_counts has the counts of the checks of the spam filter (package
// spamfilter), which alone reads them. A check has them in numbered parts, so
// that only those that have changed are written. They hold hashes made with the
// key in spam_counts_key, and never a name or an address.
//
// spam_rule_hits has how often each rule of the spam filter hit, and when it last
// did (SpamRuleHits).
//
// journal has who changed what on the site (JournalEntry). at is in Unix
// nanoseconds, and about a JSON array of names. error is empty if the action
// worked. Each kind has its own limit (journalLimits). old and new are what a change
// replaced, and with what. service, address, count and until are for logins; until is a
// time like at, or 0.
const schema = `
CREATE TABLE pending_controls (
	id          INTEGER PRIMARY KEY,
	kind        TEXT NOT NULL COLLATE BINARY,
	scope       TEXT NOT NULL COLLATE BINARY,
	message_id  TEXT NOT NULL COLLATE BINARY UNIQUE,
	moderated   INTEGER NOT NULL DEFAULT 0 CHECK (moderated IN (0, 1)),
	received    INTEGER NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	sender      TEXT NOT NULL DEFAULT '',
	serial      TEXT,
	posted      INTEGER NOT NULL DEFAULT 0,
	skipped     INTEGER NOT NULL DEFAULT 0,
	groups      TEXT,
	groups_size INTEGER NOT NULL DEFAULT 0,
	signature        TEXT NOT NULL DEFAULT '',
	signature_rank   INTEGER NOT NULL DEFAULT 0,
	signature_key    TEXT NOT NULL DEFAULT '',
	signature_reason TEXT NOT NULL DEFAULT '',
	signed           INTEGER NOT NULL DEFAULT 0,
	UNIQUE (kind, scope)
);
CREATE INDEX pending_controls_by_received ON pending_controls (received, id);

CREATE TABLE group_creations (
	name    TEXT PRIMARY KEY COLLATE BINARY,
	created INTEGER NOT NULL,
	creator TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE applied_checkgroups (
	scope  TEXT PRIMARY KEY COLLATE BINARY,
	serial TEXT NOT NULL,
	signed INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
` + appliedGroupControls + addUnknownGroups + addSpam + addJournal + addSpamDropped + addPendingTotals + addJournalKinds

const appliedGroupControls = `
CREATE TABLE applied_group_controls (
	name   TEXT PRIMARY KEY COLLATE BINARY,
	signed INTEGER NOT NULL
) WITHOUT ROWID;
`

// OldSchemaError is the error of Open for a file that an older gonn wrote,
// with the articles in it. The file can be neither used nor converted.
type OldSchemaError struct {
	Path    string
	Version int
}

func (e *OldSchemaError) Error() string {
	return fmt.Sprintf("metadata database %q is from an older gonn: it has schema version %d, and this gonn needs at least %d",
		e.Path, e.Version, oldestSchema)
}

// storedVersion returns the schema version in the header of the database file
// at path, and 0 if there is none. It only reads, while SQLite would copy the
// log of a killed daemon into the file and delete it.
//
// The header lags behind the log until the first checkpoint. If gonn was
// killed before its first sync round, an old version is therefore found only
// by openSchema, once SQLite has opened the file.
func storedVersion(path string) (int, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer file.Close()
	// The header begins with a magic string, and has PRAGMA user_version at
	// offset 60 (https://www.sqlite.org/fileformat2.html).
	const magic = "SQLite format 3\x00"
	var header [100]byte
	if _, err := io.ReadFull(file, header[:]); err != nil || string(header[:len(magic)]) != magic {
		return 0, nil // A new or damaged file. SQLite tells which.
	}
	return int(int32(binary.BigEndian.Uint32(header[60:]))), nil
}

func openSchema(ctx context.Context, db *sql.DB, path string) error {
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("could not enable WAL journal mode; SQLite reported %q", mode)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	statements := schema
	switch {
	case version == schemaVersion:
		return nil
	case version > 0 && version < oldestSchema:
		return &OldSchemaError{Path: path, Version: version}
	case version >= oldestSchema && version < schemaVersion:
		statements = strings.Join(migrations[version-oldestSchema:], "")
	case version != 0:
		return fmt.Errorf("unsupported metadata schema version %d", version)
	}
	if _, err := tx.ExecContext(ctx, statements+fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}
