-- The schema of metadata.sqlite in version 15, as gonn v0.6.0 has it. Tests
-- make old sites from it. Do not change it.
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
	serial TEXT NOT NULL
) WITHOUT ROWID;
PRAGMA user_version = 15;
