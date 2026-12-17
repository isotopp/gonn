package articles

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/cockroachdb/pebble/v2"

	"gonn/internal/pebblefs"
	"gonn/internal/spool"
	"gonn/internal/sqlbatch"
)

// maxDateAhead is how long before its date an article can have arrived.
// Admission refuses articles that are dated further ahead (RFC 5537 section
// 3.6 step 2). A Message-ID names one article and so one date. So this bounds
// the weeks in which an article can be found again.
const maxDateAhead = 24 * time.Hour

// Remember adds a history entry without a body or group memberships.
func (s *Store) Remember(ctx context.Context, entry History) error {
	return s.Record(ctx, Article{History: entry}, nil)
}

// Record files an article or history-only entry and applies associated
// withdrawals in the same commit. The callback must finish before the caller
// publishes delivery work.
//
// When it returns nil, the article is stored and survives the end of the
// process, and after the next Sync also a power loss. When it returns an
// error, nothing of the filing is there, with one exception: if the disk
// fails, or the store is closed or told to StopWaiting while the filing is
// being written, only the next start shows whether it was stored. A filing that
// finds no space to be written waits for it, and later ones are refused with an
// error that wraps ENOSPC.
//
// Concurrent calls share commits, but a failure undoes only that call's
// changes. The callback runs on the writer's goroutine, so it must be quick
// and must not call the Store.
func (s *Store) Record(ctx context.Context, article Article, apply func(Filing) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if state, err := s.State(); state != Running {
		return err
	}
	if article.MessageID == "" || article.PostedAt.IsZero() || article.ArrivedAt.IsZero() {
		return errors.New("history requires a Message-ID, posting time, and arrival time")
	}
	f := &filing{hash: hashOf(article.MessageID), article: article, apply: apply}
	if article.Body != nil {
		// Without a body, all weeks are searched: admission gives a rejected
		// article the date of its arrival, whatever its own says.
		f.from = weekOf(article.PostedAt.Add(-maxDateAhead))
	}

	// Search here, where the filings of all connections can do so at once.
	// The writer then looks only at what was committed since.
	f.searched = s.recent.commits.Load()
	err := s.read(ctx, func(v view) error { return f.search(v) })
	if err != nil {
		return err
	}
	if err := f.setGroups(); err != nil {
		return err
	}
	return s.change(ctx, &change{filing: true, apply: f.file})
}

// change queues a change for the writer and waits until it is committed. All
// that the change reads to decide what it writes, it must read in apply.
func (s *Store) change(ctx context.Context, c *change) error {
	c.ctx = ctx
	err := s.writer.Do(ctx, c)
	if errors.Is(err, sqlbatch.ErrClosed) {
		return ErrClosed
	}
	return err
}

// change is one caller's change. It is applied as a whole or not at all.
type change struct {
	ctx    context.Context
	filing bool // counted in FilingStats
	apply  func(*batch) error
}

// apply is the writer: it runs the changes one after another and commits
// those that succeed together.
func (s *Store) apply(changes []*change) []error {
	started := time.Now()
	b := s.newBatch()
	errs := make([]error, len(changes))
	filings := int64(0)
	for i, c := range changes {
		// A cancelled caller may already have given up on the result.
		if errs[i] = c.ctx.Err(); errs[i] == nil {
			errs[i] = b.run(c.apply)
		}
		if c.filing {
			filings++
		}
	}
	if err := b.commit(); err != nil {
		for i := range errs {
			if errs[i] == nil {
				errs[i] = err
			}
		}
	}
	if filings > 0 {
		s.filings.Add(filings)
		s.batches.observe(time.Since(started))
	}
	return errs
}

// batch collects changes for one commit.
type batch struct {
	s *Store
	// done are the writes of the changes that succeeded, and running those
	// of the current one.
	done, running *pebble.Batch
	// rows and runningRows are the rows of articles, owners and metabufs
	// among these writes, by key, for changes that read what an earlier one
	// wrote. nil stands for a deleted row. No other entries are read here.
	rows, runningRows map[string][]byte
	// added are the new entries of history, and numbered the marks that were
	// raised, once for each number.
	added    []hash
	numbered []*mark
	// weeks are the weeks with new entries, and forgotten those that were
	// deleted. A week can be in both.
	weeks     map[week]bool
	forgotten []week
}

// mark is the last article number of a group, which the writer keeps in
// memory. stored is what the database has once the batch is committed.
type mark struct {
	group        string
	last, stored int64
}

func (s *Store) newBatch() *batch {
	return &batch{
		s: s, done: s.db.NewBatch(), running: s.db.NewBatch(),
		rows: map[string][]byte{}, runningRows: map[string][]byte{}, weeks: map[week]bool{},
	}
}

// run applies a change, and undoes it if it fails.
func (b *batch) run(apply func(*batch) error) error {
	added, numbered := len(b.added), len(b.numbered)
	err := apply(b)
	if err == nil {
		err = b.done.Apply(b.running, nil)
	}
	if err == nil {
		for key, row := range b.runningRows {
			b.rows[key] = row
		}
	} else {
		// The history ID stays used: it must only rise.
		for _, h := range b.added[added:] {
			delete(b.s.recent.added, h)
		}
		for _, mark := range b.numbered[numbered:] {
			mark.last--
		}
		b.added, b.numbered = b.added[:added], b.numbered[:numbered]
	}
	b.running.Reset()
	clear(b.runningRows)
	return err
}

// set and delete change an entry. A batch is only memory, so they cannot
// fail; what Pebble would return for a closed batch, its Apply does too.
func (b *batch) set(key, value []byte) { _ = b.running.Set(key, value, nil) }
func (b *batch) delete(key []byte)     { _ = b.running.Delete(key, nil) }

// deleteRange deletes the entries that the batch has for these keys so far,
// and those of the database.
func (b *batch) deleteRange(keys keyRange) { _ = b.running.DeleteRange(keys.first, keys.end, nil) }

// setRow is set for rows that later changes may read. A nil row is deleted.
func (b *batch) setRow(key, row []byte) {
	b.runningRows[string(key)] = row
	if row == nil {
		b.delete(key)
	} else {
		b.set(key, row)
	}
}

// row returns the row of an article, an owner or a metabuf.
func (b *batch) row(key []byte) (row []byte, found bool, err error) {
	for _, rows := range []map[string][]byte{b.runningRows, b.rows} {
		if row, ok := rows[string(key)]; ok {
			return row, row != nil, nil
		}
	}
	err = b.s.read(context.Background(), func(v view) error {
		row, found, err = v.get(key)
		row = slices.Clone(row)
		return err
	})
	return row, found, err
}

// find returns the history ID of an article, wherever it is in history.
func (b *batch) find(messageID string) (id int64, found bool, err error) {
	h := hashOf(messageID)
	if entry, ok := b.s.recent.added[h]; ok {
		return entry.id, true, nil
	}
	err = b.s.read(context.Background(), func(v view) error {
		id, found, err = v.history(h, 0)
		return err
	})
	return id, found, err
}

// available is view.available with the changes of the batch.
func (b *batch) available(messageID string) (id int64, row articleRow, found bool, err error) {
	id, found, err = b.find(messageID)
	if err != nil || !found {
		return 0, articleRow{}, false, err
	}
	value, found, err := b.row(articleKey(id))
	if err != nil || !found {
		return 0, articleRow{}, false, err
	}
	row, err = decodeArticle(value)
	return id, row, err == nil && !row.withdrawn, err
}

// withdraw takes an available article out of its groups. Its numbers are not
// used again.
func (b *batch) withdraw(id int64, row articleRow) {
	b.removeNumbers(row)
	row.withdrawn = true
	b.setRow(articleKey(id), row.encode())
}

func (b *batch) removeNumbers(row articleRow) {
	for _, group := range row.groups {
		b.delete(groupKey(group.Group, uint64(group.Number)))
	}
}

func (b *batch) owner(messageID string, now time.Time) (ownerRow, bool, error) {
	value, found, err := b.row(stringKey(ownerPrefix, messageID))
	if err != nil || !found {
		return ownerRow{}, false, err
	}
	row, err := decodeOwner(value)
	return row, err == nil && row.expires.After(now), err
}

// remember adds an entry to history and returns its ID.
func (b *batch) remember(h hash, arrived time.Time) int64 {
	s, w := b.s, weekOf(arrived)
	s.lastID++
	b.set(historyKey(w, h), number(s.lastID))
	b.useWeek(w)
	span := s.spans[w]
	if span.last = s.lastID; span.first == 0 {
		span.first = s.lastID
	}
	s.spans[w] = span
	b.added = append(b.added, h)
	s.recent.add(h, s.lastID)
	return s.lastID
}

// useWeek must be called before an entry is added to a week.
func (b *batch) useWeek(w week) {
	s := b.s
	if _, used := s.spans[w]; !used {
		s.spans[w] = span{}
	}
	b.weeks[w] = true
	if weeks := *s.weeks.Load(); !slices.Contains(weeks, w) {
		// If nothing of this week is committed after all, searches look
		// there in vain until the next start. That does no harm.
		weeks = append(slices.Clone(weeks), w)
		slices.SortFunc(weeks, func(a, b week) int { return int(b) - int(a) })
		s.weeks.Store(&weeks)
	}
}

// forget deletes a week of history.
func (b *batch) forget(w week) {
	b.deleteRange(keyRange{historyKey(w, hash{}), historyKey(w+1, hash{})})
	b.delete(weekKey(w))
	delete(b.s.spans, w)
	delete(b.weeks, w)
	b.forgotten = append(b.forgotten, w)
}

// nextNumber gives out the next article number of a group.
func (b *batch) nextNumber(group string) int64 {
	m := b.s.marks[group]
	if m == nil {
		m = &mark{group: group}
		b.s.marks[group] = m
	}
	m.last++
	b.numbered = append(b.numbered, m)
	return m.last
}

// commit writes the changes to the database, and returns when a killed
// process would keep them.
func (b *batch) commit() error {
	s := b.s
	_ = b.running.Close()
	if b.done.Empty() {
		return b.done.Close()
	}
	if len(b.added) > 0 {
		_ = b.done.Set([]byte(lastIDKey), number(s.lastID), nil)
	}
	for w := range b.weeks {
		_ = b.done.Set(weekKey(w), s.spans[w].encode(), nil)
	}
	for _, m := range b.numbered {
		if m.stored != m.last {
			_ = b.done.Set(stringKey(markPrefix, m.group), number(m.last), nil)
			m.stored = m.last
		}
	}
	if err := s.write(b.done); err != nil {
		// The marks in memory stay ahead of the database. That can only
		// leave a gap in the numbers.
		s.recent.forget()
		return err
	}
	s.recent.commit(b.added)
	if len(b.forgotten) > 0 {
		// Readers that get the shorter list can no longer see the entries of
		// these weeks. A week that was used again stays in the list.
		weeks := slices.DeleteFunc(slices.Clone(*s.weeks.Load()), func(w week) bool {
			_, used := s.spans[w]
			return !used
		})
		s.weeks.Store(&weeks)
		s.recent.forget() // It can hold an ID only once, and these can come again.
	}
	return nil
}

// write commits a batch. Once the disk has failed, a commit never returns, so
// it is left behind then. After StopWaiting, so is one that waits for space.
func (s *Store) write(batch *pebble.Batch) error {
	if state, err := s.disk.State(); state == Failed {
		return err
	}
	if s.gaveUp.Load() {
		return pebblefs.ErrFull
	}
	done := make(chan error, 1)
	go func() {
		// This waits for the write of the log, and not for the disk: see
		// package pebblefs.
		err := batch.Commit(pebble.Sync)
		done <- errors.Join(err, batch.Close())
	}()
	stopping := s.stopping
	var tick <-chan time.Time
	for {
		select {
		case err := <-done:
			return err
		case <-s.disk.Failed():
			_, err := s.disk.State()
			return err
		case <-stopping:
			stopping = nil
			ticker := time.NewTicker(giveUpEvery)
			defer ticker.Stop()
			tick = ticker.C
		case <-tick:
			if s.disk.Held() > 0 {
				s.gaveUp.Store(true)
				return pebblefs.ErrFull
			}
		case <-s.abandoned:
			if state, err := s.disk.State(); state == Failed {
				return err
			}
			if s.disk.Held() > 0 {
				return pebblefs.ErrFull
			}
			return ErrClosed
		}
	}
}

// recent knows the last additions to history, so that the writer need not
// search for an ID that its caller has searched for a moment ago. Only the
// writer uses it, except for commits.
type recent struct {
	// commits counts the commits. A view that is made after it was read has
	// the changes of at least that many.
	commits atomic.Uint64
	// added are the additions of the last commits, and those that are about
	// to be committed. log has the same, commit by commit, the oldest first.
	added map[hash]addition
	log   [][]hash
}

type addition struct {
	commit uint64
	id     int64
}

// recentCommits is how many commits recent goes back. A filing that waits for
// the writer longer than that is searched for again.
const recentCommits = 64

func (r *recent) add(h hash, id int64) {
	r.added[h] = addition{commit: r.commits.Load() + 1, id: id}
}

// since reports whether h was added after the given commit. sure is false if
// recent does not go back that far.
func (r *recent) since(h hash, commit uint64) (added, sure bool) {
	if r.added[h].commit > commit {
		return true, true
	}
	return false, commit+uint64(len(r.log)) >= r.commits.Load()
}

func (r *recent) commit(added []hash) {
	r.log = append(r.log, added)
	if len(r.log) > recentCommits {
		for _, h := range r.log[0] {
			delete(r.added, h)
		}
		r.log = r.log[1:]
	}
	r.commits.Add(1)
}

func (r *recent) forget() {
	clear(r.added)
	r.log = nil
}

// filing is a call of Record.
type filing struct {
	article  Article
	hash     hash
	groups   []GroupMembership // without their numbers until the writer gives them out
	apply    func(Filing) error
	from     week   // the first week in which the article can have arrived
	searched uint64 // the commits that the search of the caller has seen
	batch    *batch
}

// search returns ErrKnown if the article is in history or has an owner.
func (f *filing) search(v view) error {
	known, err := v.known(f.article.MessageID, f.hash, f.from, f.article.ArrivedAt)
	if err == nil && known {
		return ErrKnown
	}
	return err
}

// setGroups checks the body and collects the groups it is filed in.
func (f *filing) setGroups() error {
	body := f.article.Body
	if body == nil {
		return nil
	}
	if body.Token.Position < 0 || body.Token.Length <= 0 {
		return fmt.Errorf("filing requires a valid token, not %+v", body.Token)
	}
	if len(body.FiledGroups) == 0 {
		return errors.New("filing requires at least one filed group")
	}
	for i, group := range body.Newsgroups {
		if group == "" || slices.Contains(body.Newsgroups[:i], group) {
			return fmt.Errorf("invalid or duplicate newsgroup %q", group)
		}
		if slices.Contains(body.FiledGroups, group) {
			f.groups = append(f.groups, GroupMembership{Group: group})
		}
	}
	// FiledGroups is a subset without repetitions if each of its names was
	// found once in Newsgroups.
	if len(f.groups) != len(body.FiledGroups) {
		return fmt.Errorf("filed groups %q are not a subset of the newsgroups %q", body.FiledGroups, body.Newsgroups)
	}
	return nil
}

// file is the part of Record that the writer runs.
func (f *filing) file(b *batch) error {
	// An owner is recorded only together with the history of the same
	// article, so recent additions to history cover new owners too.
	added, sure := b.s.recent.since(f.hash, f.searched)
	if added {
		return ErrKnown
	}
	if !sure {
		// Every entry of the current batch is recent, so this finds the rest.
		if err := b.s.read(context.Background(), f.search); err != nil {
			return err
		}
	}
	id := b.remember(f.hash, f.article.ArrivedAt)
	if f.article.Body != nil {
		row := articleRow{
			token: f.article.Body.Token, posted: f.article.PostedAt, arrived: f.article.ArrivedAt,
			messageID: f.article.MessageID, groups: f.groups,
		}
		for i := range row.groups {
			group := &row.groups[i]
			group.Number = b.nextNumber(group.Group)
			b.set(groupKey(group.Group, uint64(group.Number)), []byte(row.messageID))
		}
		b.setRow(articleKey(id), row.encode())
		b.set(referenceKey(row.token.BufferID, id), nil)
	}
	if f.apply == nil {
		return nil
	}
	f.batch = b
	return f.apply(f)
}

// Token implements Filing.
func (f *filing) Token(messageID string) (spool.Token, error) {
	_, row, found, err := f.batch.available(messageID)
	if err != nil {
		return spool.Token{}, err
	}
	if !found {
		return spool.Token{}, spool.ErrUnavailable
	}
	return row.token, nil
}

// Withdraw implements Filing.
func (f *filing) Withdraw(messageID string) error {
	id, row, found, err := f.batch.available(messageID)
	if err == nil && found {
		f.batch.withdraw(id, row)
	}
	return err
}

// RecordOwner implements Filing. The owner must be that of the article being
// filed.
func (f *filing) RecordOwner(history History, owner PostOwnership) error {
	if history.MessageID != f.article.MessageID {
		return fmt.Errorf("the filing of %s cannot record an owner of %s", f.article.MessageID, history.MessageID)
	}
	if owner.AccountID == "" || !owner.ExpiresAt.After(history.ArrivedAt) {
		return errors.New("post ownership requires an account and a future expiry")
	}
	if _, owned, err := f.batch.owner(history.MessageID, history.ArrivedAt); err != nil {
		return err
	} else if owned {
		return ErrKnown
	}
	row := ownerRow{expires: owner.ExpiresAt, key: owner.Key, account: owner.AccountID}
	f.batch.setRow(stringKey(ownerPrefix, history.MessageID), row.encode())
	return nil
}

// OwnedPostKey implements Filing.
func (f *filing) OwnedPostKey(messageID, accountID string, now time.Time) ([32]byte, bool, error) {
	row, owned, err := f.batch.owner(messageID, now)
	if err != nil || !owned || row.account != accountID {
		return [32]byte{}, false, err
	}
	return row.key, true, nil
}
