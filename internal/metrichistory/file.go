package metrichistory

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"modernc.org/sqlite"

	"github.com/isotopp/gonn/internal/disksync"
)

// schemaVersion is the user_version of the file. A file with another one is set
// aside like a damaged one, so nothing has to be migrated.
const schemaVersion = 1

// A row has the values of all series at one time, because a row for each value
// would make a sample change a page for each series, and be four times as large.
const schema = `
CREATE TABLE series (
	id   INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT    NOT NULL UNIQUE,
	kind TEXT    NOT NULL,
	peer TEXT    NOT NULL,          -- '' for the site's own
	last INTEGER NOT NULL           -- the latest hour with a value
) STRICT;

CREATE TABLE minutes (
	at   INTEGER PRIMARY KEY,       -- minutes since the Unix epoch
	data BLOB NOT NULL              -- see encode
) STRICT;

CREATE TABLE hours (
	at   INTEGER PRIMARY KEY,       -- hours since the Unix epoch
	data BLOB NOT NULL
) STRICT;
`

// asideSuffix is added to the name of a damaged file. There is at most one.
const asideSuffix = ".damaged"

// errDamaged marks a file whose content cannot be used.
var errDamaged = errors.New("not a usable history of metrics")

// damaged reports whether the content of the file is the reason for err.
func damaged(err error) bool {
	if errors.Is(err, errDamaged) {
		return true
	}
	const corrupt, notADatabase = 11, 26 // SQLITE_CORRUPT and SQLITE_NOTADB.
	of, ok := errors.AsType[*sqlite.Error](err)
	return ok && (of.Code()&0xff == corrupt || of.Code()&0xff == notADatabase)
}

// known is a series in the file.
type known struct {
	id   int64
	kind Kind
	peer string
	last int64
}

// open opens the file unless it is open, and makes a missing one. It sets a damaged
// one aside.
func (h *History) open(ctx context.Context) error {
	h.files.RLock()
	spoiled := h.spoiled
	h.files.RUnlock()
	if h.db != nil && spoiled == nil {
		return nil
	}
	h.close()
	if spoiled == nil {
		db, series, err := openFile(ctx, h.options.Path)
		if err == nil {
			h.use(db, series)
			return nil
		}
		if !damaged(err) {
			return err
		}
		spoiled = err
	}
	if err := h.setAside(spoiled); err != nil {
		return err
	}
	db, series, err := openFile(ctx, h.options.Path)
	if err != nil {
		return err
	}
	h.use(db, series)
	return nil
}

func (h *History) use(db *sql.DB, series map[string]*known) {
	h.files.Lock()
	h.db = db
	h.files.Unlock()
	h.known, h.hour = series, 0
}

// close closes the file, once nobody reads it.
func (h *History) close() {
	h.files.Lock()
	defer h.files.Unlock()
	if h.db != nil {
		_ = h.db.Close() // What was written is kept or lost as in a crash.
		h.db = nil
	}
}

// setAside renames the file, over one that was set aside before.
func (h *History) setAside(why error) error {
	path := h.options.Path
	aside := path + asideSuffix
	if err := os.Rename(path, aside); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	h.files.Lock()
	h.spoiled = nil
	h.files.Unlock()
	if h.due(&h.asideLogged) {
		h.options.Log.Warn("the history of metrics is damaged and is set aside, a new one begins", "file", aside, "error", why)
	}
	return nil
}

func openFile(ctx context.Context, path string) (*sql.DB, map[string]*known, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, err
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, nil, err
	}
	if err := file.Close(); err != nil {
		return nil, nil, err
	}
	uri := url.URL{Scheme: "file", Path: path}
	params := uri.Query()
	params.Add("mode", "rw")
	params.Add("_pragma", "busy_timeout(1000)")
	// In WAL mode this syncs only when the log goes into the file, every few
	// thousand pages, and not for each sample.
	params.Add("_pragma", disksync.Synchronous)
	params.Add("_pragma", "temp_store(MEMORY)")
	uri.RawQuery = params.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, nil, err
	}
	// Enough for the sample and some readers beside each other.
	db.SetMaxOpenConns(4)
	series, err := prepare(ctx, db)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return db, series, nil
}

// prepare makes the tables in an empty file, and reads the series of another.
func prepare(ctx context.Context, db *sql.DB) (map[string]*known, error) {
	var version, objects int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return nil, err
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&objects); err != nil {
		return nil, err
	}
	if version != schemaVersion && (version != 0 || objects > 0) {
		return nil, fmt.Errorf("%w: it has version %d, not %d", errDamaged, version, schemaVersion)
	}
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return nil, err
	}
	if mode != "wal" {
		return nil, fmt.Errorf("could not enable WAL journal mode; SQLite reported %q", mode)
	}
	if version == 0 {
		return map[string]*known{}, transact(ctx, db, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, fmt.Sprintf("%s; PRAGMA user_version = %d", schema, schemaVersion))
			return err
		})
	}
	series := map[string]*known{}
	rows, err := db.QueryContext(ctx, "SELECT name, id, kind, peer, last FROM series")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var s known
		if err := rows.Scan(&name, &s.id, &s.kind, &s.peer, &s.last); err != nil {
			return nil, err
		}
		series[name] = &s
	}
	return series, rows.Err()
}

func transact(ctx context.Context, db *sql.DB, do func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := do(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// write keeps the values of the minute of at, in place of others that the minute
// has, and makes the hour's anew from its minutes. So the hour is right also after
// a crash. All is one transaction. After an error the file must be closed, because
// known may have what was not written.
func (h *History) write(ctx context.Context, at time.Time, values []value) error {
	minute := at.Unix() / 60
	hour := minute / 60
	return transact(ctx, h.db, func(tx *sql.Tx) error {
		all := make([]number, 0, len(values))
		for _, v := range values {
			id, err := h.seriesID(ctx, tx, v.Reading, hour)
			if err != nil {
				return err
			}
			all = append(all, number{id, v.value})
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO minutes (at, data) VALUES (?, ?)", minute, encode(all)); err != nil {
			return err
		}
		if err := h.writeHour(ctx, tx, hour); err != nil {
			return err
		}
		return h.tidy(ctx, tx, minute, hour)
	})
}

// seriesID returns the ID of a series that has a value in hour.
func (h *History) seriesID(ctx context.Context, tx *sql.Tx, r Reading, hour int64) (int64, error) {
	s := h.known[r.Name]
	if s != nil && s.last >= hour && s.kind == r.Kind && s.peer == r.Peer {
		return s.id, nil
	}
	next := &known{kind: r.Kind, peer: r.Peer, last: hour}
	if s != nil {
		next.last = max(hour, s.last)
	}
	err := tx.QueryRowContext(ctx, `INSERT INTO series (name, kind, peer, last) VALUES (?, ?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET kind = excluded.kind, peer = excluded.peer, last = excluded.last RETURNING id`,
		r.Name, string(r.Kind), r.Peer, next.last).Scan(&next.id)
	if err != nil {
		return 0, err
	}
	h.known[r.Name] = next
	return next.id, nil
}

func (h *History) writeHour(ctx context.Context, tx *sql.Tx, hour int64) error {
	folds := map[int64]*fold{}
	err := each(ctx, tx, "minutes", hour*60, hour*60+59, func(_ int64, n number) {
		f := folds[n.series]
		if f == nil {
			f = &fold{}
			folds[n.series] = f
		}
		f.add(n.value)
	})
	if err != nil {
		return err
	}
	kinds := make(map[int64]Kind, len(h.known))
	for _, s := range h.known {
		kinds[s.id] = s.kind
	}
	all := make([]number, 0, len(folds))
	for id, f := range folds {
		all = append(all, number{id, f.of(kinds[id])})
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO hours (at, data) VALUES (?, ?)", hour, encode(all))
	return err
}

// tidy deletes what is older than the periods, or as far ahead, which a clock that
// was wrong has left. It deletes two rows at most at each end, where one goes out of
// date at a time. So a clock that is wrong for a moment does not cost the history.
func (h *History) tidy(ctx context.Context, tx *sql.Tx, minute, hour int64) error {
	far := func(table string, now, kept int64) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE at IN (SELECT at FROM "+table+" WHERE at <= ? ORDER BY at LIMIT 2)", now-kept); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE at IN (SELECT at FROM "+table+" WHERE at >= ? ORDER BY at DESC LIMIT 2)", now+kept)
		return err
	}
	if err := far("minutes", minute, minutesKept); err != nil {
		return err
	}
	if hour == h.hour {
		return nil
	}
	h.hour = hour
	if err := far("hours", hour, hoursKept); err != nil {
		return err
	}
	// A series goes when no row can have it any more.
	rows, err := tx.QueryContext(ctx, `DELETE FROM series WHERE last < (SELECT min(at) FROM hours)
		AND last < (SELECT min(at) / 60 FROM minutes) RETURNING name`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		delete(h.known, name)
	}
	return rows.Err()
}

// number is a value of the series with an ID.
type number struct {
	series int64
	value  float64
}

// encode sorts the numbers by their series, and writes for each the difference to
// the series before as a varint, and the value in 8 bytes.
func encode(all []number) []byte {
	slices.SortFunc(all, func(a, b number) int { return cmp.Compare(a.series, b.series) })
	data := make([]byte, 0, 10*len(all))
	before := int64(0)
	for _, n := range all {
		data = binary.AppendUvarint(data, uint64(n.series-before))
		data = binary.LittleEndian.AppendUint64(data, math.Float64bits(n.value))
		before = n.series
	}
	return data
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// each calls do for all numbers of a table from one time to another, in the order of
// time.
func each(ctx context.Context, from querier, table string, first, last int64, do func(at int64, n number)) error {
	rows, err := from.QueryContext(ctx, "SELECT at, data FROM "+table+" WHERE at BETWEEN ? AND ? ORDER BY at", first, last)
	if err != nil {
		return err
	}
	defer rows.Close()
	var at int64
	var data sql.RawBytes
	for rows.Next() {
		if err := rows.Scan(&at, &data); err != nil {
			return err
		}
		n := number{}
		for left := []byte(data); len(left) > 0; {
			gap, size := binary.Uvarint(left)
			if size <= 0 || len(left) < size+8 {
				return fmt.Errorf("%w: the values of %d in %s are cut off", errDamaged, at, table)
			}
			n.series += int64(gap)
			n.value = math.Float64frombits(binary.LittleEndian.Uint64(left[size:]))
			do(at, n)
			left = left[size+8:]
		}
	}
	return rows.Err()
}
