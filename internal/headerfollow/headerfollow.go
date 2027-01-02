// Package headerfollow keeps the header file (package headerfile) in step with
// the article store. A Follower reads what was filed, some time after it was,
// and adds a row for each article. Filing knows nothing of it and never waits
// for it.
//
// The file can be lost at any time, because the articles have all that is in it.
// So a start, a crash, a damaged file and a first start are the same work, which
// only begins at another place: the Follower goes on after the last row it finds.
//
// A file that can still be searched is made again beside itself. The new one is in
// headers.new until it has all articles, and the old one goes on being followed.
// Then two renames put the new one in its place:
//
//	headers     -> headers.old
//	headers.new -> headers
//
// So at a start headers is whole whenever it is there. If only headers.old is, the
// second rename is missing, and the old file is taken back. What is in headers.new
// at a start is thrown away, since nothing says whether it is whole.
package headerfollow

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/latency"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spool"
)

// Dirname is the name of the header file's directory in a site's storage
// directory.
const Dirname = "headers"

const (
	// lookEvery is how often the Follower looks for new articles once it has
	// them all. One look at an idle store takes some microseconds, and filing
	// need not wake anybody.
	lookEvery = time.Second
	// pageSize is how many articles are read at a time. It takes some
	// milliseconds, so the Follower can give way in between.
	pageSize = 500
	// While restRate articles a second are filed, the Follower rests as long as it
	// works. With more it rests longer in proportion, up to mostRest times as long.
	// So it keeps up with thousands of articles a second, more than any feed has
	// for long. When peers send as fast as gonn can take it, filing comes first,
	// and the file catches up afterwards.
	restRate = 1000
	mostRest = 10
	// longestRest is for a page that took long because of the disk.
	longestRest = time.Second

	// tendEvery is how often the file is synced and its oldest segments are
	// deleted. What was not synced before a crash is made again.
	tendEvery = time.Minute
	// spaceRetry and failureRetry are how long the Follower waits after an error.
	spaceRetry   = 10 * time.Second
	failureRetry = time.Minute
	// repairEvery limits how often a damaged file is made again, or a bad disk
	// would keep gonn at it.
	repairEvery = 24 * time.Hour
	// renewEvery limits how often the file is made again only to be smaller, and
	// minGone is how many rows for articles that are gone make it worth it: about
	// a segment.
	renewEvery = 24 * time.Hour
	minGone    = 500_000
	// An article whose reading fails is tried again every unreadEvery. After patience
	// the file goes on without it: the disk has not recovered.
	unreadEvery = 15 * time.Second
	patience    = time.Minute
	// retryEvery is how long the Follower waits, after it gave up a new file, before
	// it begins another one by itself.
	retryEvery = time.Hour
	// margin is how many bytes a new file beside the old one leaves of what can be
	// written before gonn takes no more articles. Between two looks at the free
	// space a page is written, and others write too.
	margin = 128 << 20
	// rowSize is what a row takes at most on average, to say how much room a file
	// needs. Those of a feed take about 130 bytes.
	rowSize = 200
	// leastMargin is the margin for a file that lacks little: some blocks.
	leastMargin = 1 << 20

	// repairedFile and renewedFile have the time when the file was last made again
	// because it was damaged, and to be smaller. They are in the directory of the
	// segments.
	repairedFile = "repaired"
	renewedFile  = "renewed"
	// unreadableFile has the number of articles that the file lacks because they
	// could not be read, and the history ID of the last one.
	unreadableFile = "unreadable"
	// removing ends the name of a directory that is being deleted. Without it, a
	// crash could leave a file that lacks only its oldest segments, which nothing
	// would show.
	removing = ".removing"
	// making ends the name of the new file's directory, and replaced that of the
	// old one while the new one takes its place.
	making   = ".new"
	replaced = ".old"
)

// ErrOff means that there is no header file now: it is switched off, or about to
// be made.
var ErrOff = errors.New("there is no header file")

// ErrNoRoom means that the disk has no room for a second file beside the one in use.
var ErrNoRoom = errors.New("there is no room for a second header file")

var errNoRoomAtAll = errors.New("there is no room for the header file")

// State is what a Follower does.
type State int32

const (
	// Off means that the file is switched off and deleted.
	Off State = iota
	// Rebuilding means that the file is not complete yet: articles from before
	// it was opened are still being added, the oldest first. After an ordinary
	// start that takes less than a second. A file that is made again beside the old
	// one is in Stats.Rebuild, and does not change the state.
	Rebuilding
	// Following means that the file has all articles but the latest.
	Following
	// Paused means that the disk is too full. A file that was complete can still be
	// searched. One that is not complete goes on when there is room for the rest.
	Paused
	// Failed means that the last try failed, and that there will be another.
	Failed
)

// condition is what the file in use is good for. It says nothing of why the Follower
// waits, which State does.
type condition int

const (
	// unfinished means that articles from before the file was opened are missing.
	unfinished condition = iota
	// whole means that the file has all articles but the latest. Only then is it
	// Complete.
	whole
	// stalled means that a whole file could not be followed at the last try. It is
	// whole again once it has all articles.
	stalled
	// unusable means that the file cannot be opened, or cannot be followed though it
	// is not whole, or that its rows cannot be relied on. Nothing is lost if it is
	// deleted.
	unusable
)

// States lists every state, in the order of their values.
var States = []State{Off, Rebuilding, Following, Paused, Failed}

func (s State) String() string {
	switch s {
	case Off:
		return "off"
	case Rebuilding:
		return "rebuilding"
	case Following:
		return "following"
	case Paused:
		return "paused"
	case Failed:
		return "failed"
	}
	return "unknown"
}

// ArticleStore is what a Follower needs from the article store.
type ArticleStore interface {
	FiledAfter(ctx context.Context, after int64, limit int) (articles.FiledPage, error)
	LastID(ctx context.Context) (int64, error)
	OldestArticle(ctx context.Context) (int64, error)
}

var _ ArticleStore = (*articles.Store)(nil)

// Options say what a Follower follows.
type Options struct {
	// Dir is the directory of the file. The Follower deletes it and makes it
	// again.
	Dir     string
	Enabled bool
	// Articles has the articles, and Read reads one, or returns nil if it is
	// gone.
	Articles ArticleStore
	Read     func(spool.Token) ([]byte, error)
	// Paused returns why the disk is too full to write, or nothing.
	Paused func() string
	// Room returns how many bytes can be written before the disk is too full to
	// take articles. Without it there is always room for a second file.
	Room func() (int64, error)
	// Count returns how many articles there were when they were last counted, and
	// the newest history ID of that time, or false if they were not counted yet.
	// It is asked once a minute, so it must not count them itself.
	Count func() (count, last int64, counted bool)
	// Logger is the default logger if nil. File and MinGone are for tests, and
	// MinGone is minGone if 0.
	Logger  *slog.Logger
	File    headerfile.Options
	MinGone int64
	// moved is called after each rename of a directory, for tests.
	moved func()
	// removeAll and syncDirectory replace os.RemoveAll and
	// sitefile.SyncDirectory, for tests.
	removeAll, syncDirectory func(string) error
}

// Follower keeps a header file complete. Its methods may be called at the same
// time, and none waits for the file's disk except Stop.
type Follower struct {
	options Options
	log     *slog.Logger
	wake    chan struct{}
	stop    func()

	searches, threads questions

	mu      sync.Mutex
	enabled bool
	rebuild bool // asked for
	// inUse is the file that is searched, or nil. next is the one that is made beside
	// it, or nil.
	inUse, next *contents
	condition   condition // of inUse
	state       State
	reason      string

	// The rest belongs to the goroutine. It alone changes inUse, next and condition,
	// and so reads them without mu.

	// before is the newest history ID from before the start, as long as the file
	// was not opened yet. See open.
	before int64
	// fresh is whether the file was empty when it was opened. Then its rows are for
	// articles that were there a moment ago.
	fresh bool
	// cause is why there is no whole file yet, if the last one was deleted.
	cause    string
	tended   time.Time
	repaired time.Time // or zero, as renewed
	renewed  time.Time
	// nextFrom is when a file may be begun beside this one again, after one was
	// given up. firstFrom is the same for a file with none beside it.
	nextFrom, firstFrom time.Time
	// untidy is whether something may be left on the disk beside the file.
	untidy bool
	// Each of these is logged once.
	refused   bool // to repair the file again so soon
	neglected bool // housekeeping failed
	// seen is the newest history ID at the last page, and seenAt its time.
	seen   int64
	seenAt time.Time
}

// contents is a file and how far it has come.
type contents struct {
	file *headerfile.File
	// began is when it was opened, with had rows.
	began time.Time
	had   int
	// position is the history ID up to which the articles are in the file, or have
	// no row. behind is the number of IDs after it at the last page.
	position, behind atomic.Int64
	// unreadable is how many articles have no row because they could not be read, and
	// lastUnreadable the history ID of the last one.
	unreadable     atomic.Int64
	lastUnreadable int64
	// troubled is when reading an article first failed, or zero if a page was read
	// without that since. from is when the next page may be tried.
	troubled, from time.Time
	// repaired and renewed are those of the Follower once it uses the file. They are
	// only set for a file beside another.
	repaired, renewed time.Time
}

// Start starts a Follower. It must be called before anything is filed. Whatever is
// wrong with the file shows in Stats and in the log, and not here.
func Start(ctx context.Context, options Options) *Follower {
	f := &Follower{options: options, log: options.Logger, wake: make(chan struct{}, 1), enabled: options.Enabled}
	if f.log == nil {
		f.log = slog.Default()
	}
	if f.options.MinGone == 0 {
		f.options.MinGone = minGone
	}
	if f.options.removeAll == nil {
		f.options.removeAll = os.RemoveAll
	}
	if f.options.syncDirectory == nil {
		f.options.syncDirectory = sitefile.SyncDirectory
	}
	if options.Enabled {
		f.state = Rebuilding
	}
	var err error
	if f.before, err = options.Articles.LastID(ctx); err != nil {
		f.before = math.MaxInt64
		f.log.Warn("the header file cannot be compared with the article store", "error", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.run(ctx)
	}()
	f.stop = func() {
		cancel()
		<-done
	}
	return f
}

// Stop ends the work and closes the file.
func (f *Follower) Stop() { f.stop() }

// SetEnabled switches the file on or off. Off deletes it.
func (f *Follower) SetEnabled(enabled bool) {
	f.mu.Lock()
	changed := f.enabled != enabled
	f.enabled = enabled
	f.mu.Unlock()
	if changed {
		f.hurry()
	}
}

// Rebuild makes the file again from the articles, beside other work. The old one
// stays in use until the new one is complete. If a new one is being made already,
// that goes on. Rebuild returns ErrOff if the file is switched off, and another
// error if there is no room for a second file.
func (f *Follower) Rebuild() error {
	f.mu.Lock()
	enabled, inUse, beside := f.enabled, f.inUse, (f.condition == whole || f.condition == stalled) && f.next == nil
	f.mu.Unlock()
	if !enabled {
		return ErrOff
	}
	if inUse != nil && beside {
		if err := f.room(sizeOf(inUse.file.Stats())); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.rebuild = f.enabled
	f.mu.Unlock()
	f.hurry()
	return nil
}

// sizeOf returns about how large a new file can get. What is missing in the old one
// may be there again.
func sizeOf(file headerfile.Stats) int64 {
	return file.Bytes + file.Bytes/int64(max(file.Segments, 1))*int64(file.MissingSegments)
}

// room returns why a second file may not grow by this many bytes, or nil.
func (f *Follower) room(size int64) error {
	if why := f.options.Paused(); why != "" {
		return fmt.Errorf("%w: %w", ErrNoRoom, &control.Refusal{Words: "gonn takes no articles for lack of space", Cause: errors.New(why)})
	}
	return f.lacks(size+margin, ErrNoRoom)
}

// lacks returns an error with the numbers if this many bytes cannot be written before
// gonn takes no more articles.
func (f *Follower) lacks(size int64, noRoom error) error {
	if f.options.Room == nil {
		return nil
	}
	room, err := f.options.Room()
	if err != nil {
		return fmt.Errorf("free space for the header file: %w", err)
	}
	if room < size {
		return fmt.Errorf("%w: it needs %d MiB, and gonn can write %d MiB before it takes no more articles",
			noRoom, (size+1<<20-1)>>20, max(room, 0)>>20)
	}
	return nil
}

// needs returns the room that a file must have to get this many more rows, without
// an old one beside it. What it leaves free is in proportion, so that a start on a
// disk near its limit can still add the last rows.
func needs(rows int64) int64 {
	if rows == 0 {
		return 0
	}
	size := rows * rowSize
	return size + min(max(size, leastMargin), margin)
}

func (f *Follower) hurry() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// Search searches the file, as headerfile.File.Search does. The newest articles
// are missing unless the file is Complete. Without a file it returns ErrOff.
// Stats counts and times it.
func (f *Follower) Search(ctx context.Context, query headerfile.Query) ([]headerfile.Hit, error) {
	return f.ask(ctx, &f.searches, func(file *headerfile.File) ([]headerfile.Hit, error) { return file.Search(ctx, query) })
}

// Thread is headerfile.File.Thread, with the limits of Search.
func (f *Follower) Thread(ctx context.Context, messageIDs []string, limit int) ([]headerfile.Hit, error) {
	return f.ask(ctx, &f.threads, func(file *headerfile.File) ([]headerfile.Hit, error) { return file.Thread(ctx, messageIDs, limit) })
}

// questions counts the searches or the thread lookups since the start.
type questions struct {
	answered        latency.Histogram
	failed, aborted atomic.Int64
}

func (q *questions) snapshot() Questions {
	return Questions{Answered: q.answered.Snapshot(), Failed: q.failed.Load(), Aborted: q.aborted.Load()}
}

// ask puts a question to the file and counts it. One that the file did not look
// at does not count: there is no file, or a word of the search is empty.
func (f *Follower) ask(ctx context.Context, asked *questions, question func(*headerfile.File) ([]headerfile.Hit, error)) ([]headerfile.Hit, error) {
	began := time.Now()
	var inUse *contents
	var hits []headerfile.Hit
	for {
		f.mu.Lock()
		last := inUse
		inUse = f.inUse
		f.mu.Unlock()
		if inUse == nil || inUse == last {
			return nil, ErrOff
		}
		var err error
		if hits, err = question(inUse.file); !errors.Is(err, headerfile.ErrClosed) {
			return hits, asked.count(ctx, time.Since(began), err)
		}
		// Another file has taken its place, or there is none now.
	}
}

// count counts an answer, and returns its error.
func (q *questions) count(ctx context.Context, took time.Duration, err error) error {
	switch {
	case err == nil:
		q.answered.Observe(took)
	case errors.Is(err, headerfile.ErrEmptyWord):
	case ctx.Err() != nil:
		q.aborted.Add(1)
	default:
		q.failed.Add(1)
	}
	return err
}

// State returns what the Follower does, and why if it is Paused or Failed. It
// asks no disk.
func (f *Follower) State() (state State, reason string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, f.reason
}

// Complete reports whether there is a file that has all articles but the latest. It
// may be Paused or Failed since. A search can rely on it only then.
//
// It stays true while the file is made again, and also if parts of the file are
// damaged. Those are some thousand rows of millions, and without the file a search
// would find less.
//
// Nor does an article that cannot be read change it, while the Follower tries that
// again for up to patience and once it goes on without it: Stats.Unreadable has the
// number.
//
// It is false while the file cannot be followed, unless the article store is the
// reason or the disk is too full: gonn takes no articles then either.
func (f *Follower) Complete() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.complete()
}

// complete is Complete for those that hold mu.
func (f *Follower) complete() bool { return f.inUse != nil && f.condition == whole }

// Stats says what the file has and how far it is behind.
type Stats struct {
	Enabled bool
	State   State
	// Reason is why the state is Paused or Failed, or why a file is Rebuilding
	// although there was one.
	Reason string
	// Complete is what Follower.Complete returns.
	Complete bool
	// File is zero without a file.
	File headerfile.Stats
	// Unreadable is how many articles the file lacks because the disk failed to read
	// them.
	Unreadable int64
	// Behind is how many articles were filed since the last one that was looked
	// at. Rejected ones count too, as they have a history ID. Lag is how long ago
	// the first of the others arrived. Both are 0 if there is none, and while the
	// file is switched off.
	Behind int64
	Lag    time.Duration
	// Rebuild is about the new file that is made beside this one, or nil. All else
	// is about the file in use.
	Rebuild *Rebuild
	// Searches and Threads count the calls of Search and Thread since the start.
	Searches, Threads Questions
}

// Rebuild says how far a new file is.
type Rebuild struct {
	Began time.Time
	Rows  int
	Bytes int64
	// Behind is how many articles are left to look at, as Stats.Behind.
	Behind int64
}

// Questions counts what a header file was asked. Answered times the answers.
// Aborted ones ended with their context, because the client went or the time was
// up. Failed ones had another error.
type Questions struct {
	Answered        latency.Snapshot
	Failed, Aborted int64
}

// Stats returns the numbers of now. It asks the article store for Behind and Lag,
// and returns the rest also with an error. This takes about 2 µs, and 20 µs while the
// file is behind, so a scrape may call it.
func (f *Follower) Stats(ctx context.Context) (Stats, error) {
	f.mu.Lock()
	stats, inUse := Stats{Enabled: f.enabled, State: f.state, Reason: f.reason, Complete: f.complete()}, f.inUse
	next := f.next
	f.mu.Unlock()
	stats.Searches, stats.Threads = f.searches.snapshot(), f.threads.snapshot()
	var after int64
	if inUse != nil {
		after, stats.File, stats.Unreadable = inUse.position.Load(), inUse.file.Stats(), inUse.unreadable.Load()
	}
	if next != nil {
		made := next.file.Stats()
		stats.Rebuild = &Rebuild{Began: next.began, Rows: made.Rows, Bytes: made.Bytes, Behind: next.behind.Load()}
	}
	if !stats.Enabled {
		return stats, nil
	}
	for {
		page, err := f.options.Articles.FiledAfter(ctx, after, 100)
		if err != nil {
			return stats, err
		}
		if len(page.Articles) > 0 {
			stats.Behind = page.Last - after
			stats.Lag = max(time.Since(page.Articles[0].ArrivedAt), 0)
			return stats, nil
		}
		if after = page.Through; after >= page.Last {
			return stats, nil
		}
	}
}

func (f *Follower) run(ctx context.Context) {
	defer func() {
		if f.next != nil {
			_ = f.next.file.Close() // The next start throws it away.
		}
		if f.inUse == nil {
			return
		}
		if err := f.inUse.file.Close(); err != nil {
			f.log.Warn("close the header file", "error", err)
		}
	}()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-f.wake:
		}
		wait, err := f.step(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			wait = f.failed(err)
		}
		timer.Reset(wait)
	}
}

// step does a small part of the work, and returns how long to wait before the next.
func (f *Follower) step(ctx context.Context) (time.Duration, error) {
	f.mu.Lock()
	enabled, rebuild := f.enabled, f.rebuild
	f.mu.Unlock()
	if !enabled {
		if err := f.discard(); err != nil {
			return 0, err
		}
		f.enter(Off, "")
		return time.Hour, nil // Until something wakes it.
	}
	if rebuild {
		if err := f.asked(); err != nil {
			return 0, err
		}
	}
	// failure is what went wrong with the file in use.
	var failure error
	if f.inUse != nil && time.Since(f.tended) >= tendEvery {
		// Also on a full disk, since it gives space back.
		if failure = f.tend(ctx); f.inUse == nil {
			return 0, failure
		}
	}
	if f.inUse == nil {
		if err := f.open(); err != nil {
			return 0, err
		}
	}
	var why error
	if full := f.options.Paused(); full != "" {
		why = errors.New(full)
		f.abandon(why)
	}
	// A whole file only grows with the feed, by a small part of what the article
	// store takes for the same articles. So it goes on until gonn takes no more.
	if f.condition == unfinished || f.condition == unusable {
		var err error
		if why, err = f.finish(ctx, why); err != nil {
			return 0, err
		}
	}
	if why != nil {
		f.enter(Paused, why.Error())
		return lookEvery, nil
	}
	if stats := f.inUse.file.Stats(); stats.DamagedBlocks+stats.MissingSegments > 0 && f.mayBegin() {
		why := fmt.Sprintf("%d damaged blocks and %d missing segments", stats.DamagedBlocks, stats.MissingSegments)
		if f.mayRepair(why) && f.begin(sizeOf(stats), time.Now(), time.Time{}) {
			f.log.Warn(damaged, "why", why)
		}
		// Searches still find the rest.
	}

	began := time.Now()
	last, behind := f.seen, false
	if failure == nil && !began.Before(f.inUse.from) {
		last, behind, failure = f.follow(ctx)
	}
	if failure != nil {
		if ctx.Err() != nil {
			return 0, failure
		}
		wait := f.failed(failure)
		if f.next == nil || errors.As(failure, new(storeError)) {
			return wait, nil
		}
		// The new file goes on, and is what helps.
		f.inUse.from = began.Add(wait)
	}
	// New articles come first, so that searches do not miss them for longer.
	if f.next != nil && !behind && !began.Before(f.next.from) {
		newest, err := f.build(ctx)
		if err != nil {
			return 0, err
		}
		last, behind = max(last, newest), f.next != nil
	}
	last = max(last, f.seen)
	filed, since := last-f.seen, began.Sub(f.seenAt)
	f.seen, f.seenAt = last, began
	if behind {
		return Rest(time.Since(began), filed, since, mostRest), nil
	}
	return lookEvery, nil
}

// finish returns why the file, which is not complete, cannot get its next page: full,
// or that there is no room for all that is missing.
//
// It is asked again before each page. What is missing gets less by at least as much
// as the file takes, so only others can use up the room. Then the file is deleted,
// since it is of no use yet and the articles need the space, unless it lacks little.
// The next one would need the room for all rows. That is more than there is now, but
// others may give some back and take it again, so it also waits for retryEvery.
func (f *Follower) finish(ctx context.Context, full error) (why, err error) {
	missing, err := f.missing(ctx)
	if err != nil {
		return nil, err
	}
	if why = full; why == nil {
		why = f.lacks(needs(missing), errNoRoomAtAll)
	}
	if file := f.inUse.file.Stats(); why != nil && file.Bytes > 0 && missing > int64(file.Rows)/10 {
		f.log.Warn(givenUpFirst, "why", why, "rows", file.Rows, "missing", missing)
		renewed := f.renewed
		if err := f.discard(); err != nil {
			return nil, err
		}
		f.renewed, f.firstFrom = renewed, time.Now().Add(retryEvery)
		return why, f.reopen()
	}
	if why == nil && time.Now().Before(f.firstFrom) {
		why = fmt.Errorf("there was no room for the header file, and gonn tries again at %s", f.firstFrom.UTC().Format(time.RFC3339))
	}
	return why, nil
}

// givenUpFirst is logged when a file goes that searches never used.
const givenUpFirst = "an unfinished header file is deleted for lack of room"

// missing returns about how many rows the file lacks, and rather too many: rejected
// articles have a history ID too, and count until the articles have been counted.
func (f *Follower) missing(ctx context.Context) (int64, error) {
	last, err := f.options.Articles.LastID(ctx)
	if err != nil {
		return 0, storeError{err}
	}
	ahead := max(last-f.inUse.position.Load(), 0)
	count, counted, ok := f.options.Count()
	if !ok {
		return ahead, nil
	}
	present := count + max(last-counted, 0)
	if f.fresh {
		// An older file can have many rows for articles that are gone.
		present -= int64(f.inUse.file.Stats().Rows)
	}
	return min(ahead, max(present, pageSize)), nil
}

// asked does what Rebuild asked for.
func (f *Follower) asked() error {
	const again = "the header file is made again, as asked"
	switch {
	case f.next != nil, f.condition == unfinished && f.inUse != nil && f.fresh:
		f.firstFrom = time.Time{}
		f.log.Info("the header file is being made again already")
	case f.condition == unusable:
		if err := f.discard(); err != nil {
			return err
		}
		f.repaired = time.Time{}
		f.log.Info(again)
	case f.condition == unfinished:
		return nil // Later. It is not for long, as the file was there at the start.
	case f.begin(sizeOf(f.inUse.file.Stats()), time.Time{}, time.Time{}):
		f.log.Info(again)
	}
	f.mu.Lock()
	f.rebuild = false
	f.mu.Unlock()
	return nil
}

// mayBegin reports whether the Follower may make a new file beside this one by
// itself.
func (f *Follower) mayBegin() bool {
	return f.next == nil && f.condition == whole && !time.Now().Before(f.nextFrom)
}

// begin begins a new file beside the one in use, and reports whether it could. The
// times are for the new file.
func (f *Follower) begin(size int64, repaired, renewed time.Time) bool {
	dir := f.options.Dir + making
	err := f.room(size)
	if err == nil {
		err = f.options.removeAll(dir)
	}
	var file *headerfile.File
	if err == nil {
		file, err = headerfile.Open(dir, f.options.File)
	}
	if err != nil {
		f.nextFrom = time.Now().Add(retryEvery)
		f.log.Warn(notMadeAgain, "error", err)
		return false
	}
	remember(dir, repairedFile, repaired)
	remember(dir, renewedFile, renewed)
	next := &contents{file: file, began: time.Now(), repaired: repaired, renewed: renewed}
	next.behind.Store(f.seen)
	f.mu.Lock()
	f.next = next
	f.mu.Unlock()
	return true
}

const notMadeAgain = "the header file cannot be made again now, the old one stays in use"

// build adds the next page of articles to the new file, and puts it in the place of
// the old one once it has them all. It returns the newest history ID there is. What
// goes wrong with the new file is no error: the old one is still there.
func (f *Follower) build(ctx context.Context) (last int64, err error) {
	if err := f.room(0); err != nil {
		f.abandon(err)
		return 0, nil
	}
	next := f.next
	page, err := f.options.Articles.FiledAfter(ctx, next.position.Load(), pageSize)
	if err != nil {
		return 0, storeError{err}
	}
	if err := f.add(ctx, next, f.options.Dir+making, page); err != nil {
		if ctx.Err() != nil {
			return 0, err
		}
		f.abandon(err)
		return 0, nil
	}
	if lost, before := next.unreadable.Load(), f.inUse.unreadable.Load(); f.condition == whole && lost > before {
		f.abandon(fmt.Errorf("it lacks %d articles that cannot be read, and the old one lacks %d", lost, before))
		return 0, nil
	}
	if next.behind.Load() > 0 {
		return page.Last, nil
	}
	f.replace()
	return page.Last, nil
}

// replace puts the new file in the place of the old one.
func (f *Follower) replace() {
	next, dir := f.next, f.options.Dir
	err := next.file.Sync()
	if err == nil {
		err = f.remove(dir + replaced)
	}
	if err == nil {
		// Without the directory of the old one there is nothing in the way.
		if err = f.move(f.inUse.file, dir+replaced); errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	}
	if err == nil {
		if err = f.move(next.file, dir); err != nil {
			err = errors.Join(err, f.move(f.inUse.file, dir))
		}
	}
	if err != nil {
		f.abandon(err)
		return
	}
	old := f.inUse.file
	f.mu.Lock()
	f.inUse, f.next, f.condition = next, nil, whole
	f.mu.Unlock()
	f.repaired, f.renewed = next.repaired, next.renewed
	f.cause, f.refused, f.tended = "", false, time.Time{}
	_ = old.Close() // It goes anyway. Its searches come to their end, or are asked again.
	stats := next.file.Stats()
	f.log.Info("the new header file is complete and replaces the old one",
		"rows", stats.Rows, "before", old.Stats().Rows, "took", time.Since(next.began).Round(time.Millisecond))
	f.tidy()
}

// tidy deletes what is beside the file. If that fails, the file is as good as before,
// and tend tries again.
func (f *Follower) tidy() {
	dir := f.options.Dir
	// A power loss must not take back the renames after the old file is gone.
	err := f.options.syncDirectory(filepath.Dir(dir))
	if err == nil && f.next == nil {
		err = f.options.removeAll(dir + making)
	}
	if err == nil {
		err = f.remove(dir + replaced)
	}
	f.untidy = err != nil
	if err != nil {
		f.neglect(err)
	}
}

// neglect logs that housekeeping failed, once until it works again. It is tried again
// after tendEvery, and following goes on.
func (f *Follower) neglect(err error) {
	if !f.neglected {
		f.neglected = true
		f.log.Warn("the header file is not tidied up, gonn tries again", "error", err)
	}
}

// abandon gives up the new file, if there is one. Its space is free again.
func (f *Follower) abandon(why error) {
	if f.next == nil {
		return
	}
	f.nextFrom = time.Now().Add(retryEvery)
	f.log.Warn("the new header file is given up, the old one stays in use", "why", why)
	if err := f.drop(); err != nil {
		f.untidy = true
		f.neglect(err)
	}
}

// drop deletes the new file.
func (f *Follower) drop() error {
	next := f.next
	f.mu.Lock()
	f.next = nil
	f.mu.Unlock()
	if next != nil {
		_ = next.file.Close()
	}
	return f.options.removeAll(f.options.Dir + making)
}

// recover gives the old file its name back if a crash came between the two renames of
// replace, and deletes what else a crash left beside the file.
func (f *Follower) recover() error {
	dir := f.options.Dir
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := os.Rename(dir+replaced, dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	f.tidy()
	return nil
}

func (f *Follower) move(file *headerfile.File, dir string) error {
	err := file.Move(dir)
	f.moved()
	return err
}

func (f *Follower) moved() {
	if f.options.moved != nil {
		f.options.moved()
	}
}

// remove deletes a directory, if it is there.
func (f *Follower) remove(dir string) error {
	gone := f.options.Dir + removing
	if err := f.options.removeAll(gone); err != nil {
		return err
	}
	if err := os.Rename(dir, gone); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	f.moved()
	return f.options.removeAll(gone)
}

// open opens the file and finds the place to go on.
func (f *Follower) open() error {
	if err := f.recover(); err != nil {
		return err
	}
	f.recall(repairedFile, &f.repaired)
	f.recall(renewedFile, &f.renewed)
	file, err := headerfile.Open(f.options.Dir, f.options.File)
	if err != nil {
		return err
	}
	stats := file.Stats()
	unreadable, lastUnreadable := recallUnreadable(f.options.Dir)
	before := f.before
	f.before = math.MaxInt64
	if stats.Last > before {
		// A power loss can take back the last articles of the store, and leave
		// their rows here. Their IDs are given out again, so the rows would stand
		// for other articles. This happens at most once a start, and is no damage
		// that could come back.
		f.log.Warn("the header file is newer than the article store and is made again", "file", stats.Last, "store", before)
		_ = file.Close()
		if err := f.discard(); err != nil {
			f.before = before
			return err
		}
		if file, err = headerfile.Open(f.options.Dir, f.options.File); err != nil {
			return err
		}
		stats, unreadable, lastUnreadable = file.Stats(), 0, 0
		f.cause = "the last file was newer than the article store"
	}
	inUse := &contents{file: file, began: time.Now(), had: stats.Rows, lastUnreadable: lastUnreadable}
	inUse.position.Store(stats.Last)
	inUse.unreadable.Store(unreadable)
	f.fresh, f.tended = stats.Rows == 0, time.Time{}
	f.mu.Lock()
	f.inUse, f.condition = inUse, unfinished
	f.mu.Unlock()
	f.enter(Rebuilding, f.cause)
	return nil
}

// follow adds the next page of articles. It returns the newest history ID there is,
// and whether the file is still behind it.
func (f *Follower) follow(ctx context.Context) (last int64, behind bool, err error) {
	inUse := f.inUse
	page, err := f.options.Articles.FiledAfter(ctx, inUse.position.Load(), pageSize)
	if err != nil {
		return 0, false, storeError{err}
	}
	if err := f.add(ctx, inUse, f.options.Dir, page); err != nil {
		return 0, false, err
	}
	if inUse.behind.Load() > 0 {
		if f.condition == unusable {
			f.become(unfinished)
		}
		if f.condition == unfinished {
			f.enter(Rebuilding, f.cause)
		} else {
			f.enter(Following, "")
		}
		return page.Last, !time.Now().Before(inUse.from), nil
	}
	if f.condition == unfinished || f.condition == unusable {
		rows := inUse.file.Stats().Rows
		f.log.Info("the header file is complete", "rows", rows, "added", rows-inUse.had, "took", time.Since(inUse.began).Round(time.Millisecond))
	}
	f.become(whole)
	f.cause = ""
	f.enter(Following, "")
	return page.Last, false, nil
}

func (f *Follower) become(c condition) {
	f.mu.Lock()
	f.condition = c
	f.mu.Unlock()
}

// add adds a page of articles to a file in a directory, and moves its position on. If
// an article cannot be read, it stops there and sets when to go on, until it has lost
// patience: then it leaves out all such articles, until a page has none.
func (f *Follower) add(ctx context.Context, to *contents, dir string, page articles.FiledPage) error {
	var failed error // of the first article that is left out, whose Message-ID is id
	var id string
	left := 0
	for _, article := range page.Articles {
		if err := ctx.Err(); err != nil {
			return err
		}
		row, ok, err := f.row(article)
		switch {
		case ok:
			if err := to.file.Append(row); err != nil {
				return err
			}
		case err == nil:
		case to.troubled.IsZero():
			to.troubled = time.Now()
			f.log.Warn("the header file waits for an article that cannot be read", "message-id", article.MessageID, "error", err)
			fallthrough
		case time.Since(to.troubled) < patience:
			to.from = time.Now().Add(unreadEvery)
			to.behind.Store(page.Last - to.position.Load())
			return nil
		default:
			if left++; failed == nil {
				failed, id = err, article.MessageID
			}
			// After a start, the last rows are added again.
			if article.HistoryID > to.lastUnreadable {
				to.lastUnreadable = article.HistoryID
				to.unreadable.Add(1)
			}
		}
		to.position.Store(article.HistoryID)
	}
	to.position.Store(page.Through)
	to.behind.Store(page.Last - page.Through)
	to.from = time.Time{}
	if left == 0 {
		to.troubled = time.Time{}
		return nil
	}
	f.log.Warn("the header file leaves out articles that cannot be read", "articles", left, "message-id", id, "error", failed)
	rememberUnreadable(dir, to.unreadable.Load(), to.lastUnreadable)
	return nil
}

// Rest returns how long to do nothing after a piece of work on the stored articles
// that took this long, if filed articles were filed in the time since. So who reads
// many articles gives way to filing. The rest is at most most times the work.
func Rest(took time.Duration, filed int64, since time.Duration, most float64) time.Duration {
	if filed <= 0 || since <= 0 {
		return 0
	}
	times := min(float64(filed)/since.Seconds()/restRate, most)
	return min(time.Duration(times*float64(took)), longestRest)
}

// tend syncs the file and deletes the segments whose articles are all gone. If that
// leaves too many rows, it makes the file again. It only returns an error if the file
// cannot be followed any more. Whatever else fails is tried again the next time.
func (f *Follower) tend(ctx context.Context) error {
	f.tended = time.Now()
	// Somebody may have deleted the directory. The open segment would not show it.
	_, err := os.Stat(f.options.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if f.untidy {
		f.tidy()
	}
	oldest, storeErr := f.options.Articles.OldestArticle(ctx)
	if storeErr == nil {
		err = errors.Join(err, f.inUse.file.DeleteBefore(oldest))
	}
	err = errors.Join(err, storeErr, f.inUse.file.Sync(), f.shrink(ctx))
	switch {
	case f.inUse == nil || ctx.Err() != nil:
		return err
	case err != nil:
		f.neglect(err)
	case !f.untidy:
		f.neglected = false
	}
	return nil
}

// shrink makes the file again if most of its rows are for articles that are gone.
// Segments go only from the oldest end, so an old article in a buffer that never
// wraps keeps the rows of all that came after it to the other buffers.
func (f *Follower) shrink(ctx context.Context) error {
	if since := time.Since(f.renewed); !f.mayBegin() || f.options.Paused() != "" || since >= 0 && since < renewEvery {
		return nil
	}
	count, last, counted := f.options.Count()
	if !counted {
		return nil
	}
	newest, err := f.options.Articles.LastID(ctx)
	if err != nil {
		return storeError{err}
	}
	// What was filed since the count may all be there.
	present := count + max(newest-last, 0)
	stats := f.inUse.file.Stats()
	rows := int64(stats.Rows)
	if rows <= 2*present || rows-present < f.options.MinGone {
		return nil
	}
	now := time.Now()
	const why = "most of the header file is about articles that are gone, so it is made again to give the space back"
	if size := stats.Bytes / rows * present; f.room(size) == nil {
		if f.begin(size, f.repaired, now) {
			f.log.Info(why, "rows", rows, "articles", present)
		}
		return nil
	}
	// What the old file takes is needed more than searches with it are for a while.
	// But without room for the next one there would be no search for long.
	if err := f.lacks(needs(present)-stats.Bytes, errNoRoomAtAll); err != nil {
		f.nextFrom = now.Add(retryEvery)
		f.log.Warn(notMadeAgain, "error", err)
		return nil
	}
	f.log.Info(why+", and deleted first for lack of room", "rows", rows, "articles", present)
	if err := f.discard(); err != nil {
		return err
	}
	f.renewed, f.cause = now, "the last file was deleted to give space back"
	return f.reopen()
}

// storeError is an error of the article store. Whatever it says, it says nothing of
// the header file.
type storeError struct{ err error }

func (e storeError) Error() string { return "article store: " + e.err.Error() }
func (e storeError) Unwrap() error { return e.err }

// failed decides what to do after an error of the file in use, and returns how long to
// wait.
func (f *Follower) failed(err error) time.Duration {
	ofStore := errors.As(err, new(storeError))
	temporary := admissionstate.Classify(err) == admissionstate.Temporary
	lost := !ofStore && (errors.Is(err, headerfile.ErrOrder) || errors.Is(err, fs.ErrNotExist))
	switch {
	case ofStore:
	case lost, !temporary && f.condition == unfinished, !temporary && f.inUse == nil:
		f.become(unusable)
	case f.condition == whole:
		f.become(stalled)
	}
	switch {
	case !ofStore && errors.Is(err, headerfile.ErrFormat):
		// It can happen again as often as another gonn has run, and is no damage.
		f.log.Info("the header file is from another version of gonn and is made again", "why", err)
		if err = f.remake("the last file was from another version of gonn", f.repaired); err == nil {
			return 0
		}
	case f.next != nil && !temporary:
		// The new file takes its place.
	case lost && f.mayRepair(err.Error()):
		f.log.Warn(damaged, "why", err)
		if err = f.remake("the last file was damaged", time.Now()); err == nil {
			return 0
		}
	case temporary:
		f.abandon(err)
		f.enter(Paused, err.Error())
		return spaceRetry
	}
	f.enter(Failed, err.Error())
	return failureRetry
}

const damaged = "the header file is damaged and is made again"

// mayRepair reports whether the file may be made again now.
func (f *Follower) mayRepair(why string) bool {
	if since := time.Since(f.repaired); since < 0 || since >= repairEvery {
		return true
	}
	if !f.refused {
		f.refused = true
		f.log.Warn("the header file is damaged again, and is not made again before a day has passed, unless asked for",
			"why", why, "repaired", f.repaired)
	}
	return false
}

// remake makes a file again that cannot be used, so it is deleted first.
func (f *Follower) remake(cause string, repaired time.Time) error {
	if err := f.discard(); err != nil {
		return err
	}
	f.cause, f.repaired = cause, repaired
	return f.reopen()
}

// reopen opens a new file after discard, and saves the times that discard deleted
// with the old one.
func (f *Follower) reopen() error {
	if err := f.open(); err != nil {
		return err
	}
	remember(f.options.Dir, repairedFile, f.repaired)
	remember(f.options.Dir, renewedFile, f.renewed)
	return nil
}

// remember saves a time beside the segments. If this fails, it is known until the
// next start.
func remember(dir, name string, at time.Time) {
	if at.IsZero() {
		return
	}
	if text, err := at.MarshalText(); err == nil {
		_ = os.WriteFile(filepath.Join(dir, name), text, 0o600)
	}
}

// recall reads a time that remember saved. Without a readable one, at stays.
func (f *Follower) recall(name string, at *time.Time) {
	if text, err := os.ReadFile(filepath.Join(f.options.Dir, name)); err == nil {
		_ = at.UnmarshalText(text)
	}
}

// rememberUnreadable saves what contents.unreadable and lastUnreadable say, as remember
// does.
func rememberUnreadable(dir string, count, last int64) {
	_ = os.WriteFile(filepath.Join(dir, unreadableFile), fmt.Appendln(nil, count, last), 0o600)
}

// recallUnreadable reads what rememberUnreadable saved, or returns zeros.
func recallUnreadable(dir string) (count, last int64) {
	text, err := os.ReadFile(filepath.Join(dir, unreadableFile))
	if err != nil {
		return 0, 0
	}
	if _, err := fmt.Sscan(string(text), &count, &last); err != nil {
		return 0, 0
	}
	return count, last
}

// discard closes the file and deletes it, and a new one beside it. The next one has
// only rows for articles that are there, so it may be made smaller at any time.
func (f *Follower) discard() error {
	f.mu.Lock()
	inUse := f.inUse
	f.inUse, f.condition = nil, unfinished
	f.mu.Unlock()
	if inUse != nil {
		_ = inUse.file.Close() // It goes anyway.
	}
	f.cause, f.refused, f.renewed, f.nextFrom, f.firstFrom = "", false, time.Time{}, time.Time{}, time.Time{}
	// The others first: without the file, the old one would get its name back.
	if err := f.drop(); err != nil {
		return err
	}
	if err := f.remove(f.options.Dir + replaced); err != nil {
		return err
	}
	return f.remove(f.options.Dir)
}

// enter sets the state, and logs when the work stops for a reason and when it goes
// on.
func (f *Follower) enter(state State, reason string) {
	f.mu.Lock()
	from := f.state
	f.state, f.reason = state, reason
	f.mu.Unlock()
	stopped := from == Paused || from == Failed
	switch {
	case state == from:
	case state == Paused:
		f.log.Warn("the header file waits for space", "why", reason)
	case state == Failed:
		f.log.Warn("the header file cannot be written, gonn tries again", "error", reason)
	case state == Off:
		f.log.Info("the header file is switched off and deleted")
	case stopped:
		f.log.Info("the header file goes on")
	}
}
