-- The schema of metadata.sqlite at revision 6f5e521, the last one that kept
-- articles in it, as sqlite3 .schema prints it for a site that revision made.
-- Tests make old sites from it. Do not change it.
CREATE TABLE history (
	id          INTEGER PRIMARY KEY,
	message_id  TEXT NOT NULL COLLATE BINARY UNIQUE,
	posted_at   INTEGER NOT NULL,
	posted_ns   INTEGER NOT NULL,
	arrived_at  INTEGER NOT NULL,
	arrived_ns  INTEGER NOT NULL
);
CREATE TABLE articles (
	history_id       INTEGER PRIMARY KEY REFERENCES history (id) ON DELETE CASCADE,
	token_buffer     BLOB NOT NULL CHECK (length(token_buffer) = 16),
	token_position   INTEGER NOT NULL CHECK (token_position >= 0),
	token_length     INTEGER NOT NULL CHECK (token_length > 0),
	expires_at       INTEGER,
	from_cache       BLOB NOT NULL CHECK (length(from_cache) <= 512),
	date_cache       BLOB NOT NULL CHECK (length(date_cache) <= 512),
	subject_cache    BLOB NOT NULL CHECK (length(subject_cache) <= 512),
	newsgroups_cache BLOB NOT NULL CHECK (length(newsgroups_cache) <= 512)
, unavailable INTEGER NOT NULL DEFAULT 0 CHECK (unavailable IN (0, 1)));
CREATE TABLE article_groups (
	history_id  INTEGER NOT NULL REFERENCES articles (history_id) ON DELETE CASCADE,
	ordinal     INTEGER NOT NULL,
	name        TEXT NOT NULL COLLATE BINARY,
	filed       INTEGER NOT NULL CHECK (filed IN (0, 1)), article_number INTEGER
	CHECK (article_number IS NULL OR (filed = 1 AND article_number > 0)),
	PRIMARY KEY (history_id, ordinal),
	UNIQUE (history_id, name)
) WITHOUT ROWID;
CREATE INDEX articles_by_buffer ON articles (token_buffer);
CREATE INDEX history_by_posting_date ON history (posted_at, posted_ns);
CREATE TABLE group_number_high_water (
	name        TEXT PRIMARY KEY COLLATE BINARY,
	last_number INTEGER NOT NULL CHECK (typeof(last_number) = 'integer' AND last_number > 0)
) WITHOUT ROWID;
CREATE UNIQUE INDEX article_groups_by_number ON article_groups (name, article_number)
	WHERE article_number IS NOT NULL;
CREATE TABLE owned_posts (
	message_id TEXT PRIMARY KEY COLLATE BINARY,
	account_id TEXT NOT NULL,
	key        BLOB NOT NULL CHECK (length(key) = 32),
	expires_at INTEGER NOT NULL,
	expires_ns INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX owned_posts_by_expiry ON owned_posts (expires_at, expires_ns);
CREATE TABLE metabuf_state (
	metabuf  TEXT PRIMARY KEY COLLATE BINARY,
	member   TEXT NOT NULL COLLATE BINARY,
	turn_end INTEGER NOT NULL,
	horizon  INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
CREATE TABLE pending_controls (
	id         INTEGER PRIMARY KEY,
	kind       TEXT NOT NULL COLLATE BINARY,
	scope      TEXT NOT NULL COLLATE BINARY,
	message_id TEXT NOT NULL COLLATE BINARY UNIQUE,
	moderated  INTEGER NOT NULL DEFAULT 0 CHECK (moderated IN (0, 1)),
	received   INTEGER NOT NULL, posted INTEGER NOT NULL DEFAULT 0, sender TEXT NOT NULL DEFAULT '', skipped INTEGER NOT NULL DEFAULT 0, groups TEXT, groups_size INTEGER NOT NULL DEFAULT 0, description TEXT NOT NULL DEFAULT '', serial TEXT,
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
PRAGMA user_version = 14;
