# Test review: counting, reading, web tests (steps 1, 2 and 4), at e597fcd7

The suite is in good shape. Most tests go through what a caller sees, fake time is used almost everywhere, and there is no mock library. The findings are about a few patterns, not about the whole.

"Confirmed" means shown by a count, a search or a run. "Suspected" means concluded from reading; nothing was changed in the code to try it, because trial changes are step 3. The numbers come from scripts outside the repository.

## Measurements

| What | Number |
|---|---|
| Test files in Go | 547: 344 in the package under test, 203 external |
| Test functions | 2,020, of which 273 in `tests/` |
| Tests that use unexported names of their package | 420 (21 %), with 2,182 uses: 714 of functions, 488 of fields, the rest types, constants and variables |
| `t.Parallel` | 823 calls |
| Types with methods made for tests | 248 (stand-ins and fixtures) |
| Sleeps outside a loop | 100, almost all in a `synctest` bubble, so in fake time |
| Messages such as "login refused" that say nothing else | 12 |
| `if` conditions of four or more parts that fail a test | 170, of which 21 with six or more |
| Tests of more than 80 lines | 83, of which 57 in `tests/` |
| Groups of helpers with the same body in several packages | 17 |
| Test files in `web/` | 95, with 13,530 lines, no snapshots, no `vi.mock` |

**Where private names are used most** (tests that use them / all tests; uses):

| Package | Tests | Uses | Package | Tests | Uses |
|---|---|---|---|---|---|
| `cmd/gonn` | 83 / 100 | 374 | `storage` | 30 / 48 | 96 |
| `pgpcontrol` | 26 / 30 | 321 | `headerfile` | 10 / 27 | 70 |
| `adminapi` | 48 / 82 | 304 | `readerapi` | 3 / 104 | 68 |
| `spamfilter` | 17 / 43 | 121 | `nntp` | 7 / 147 | 66 |
| `attention` | 7 / 12 | 111 | `management` | 26 / 93 | 58 |
| `headerfollow` | 36 / 45 | 101 | `spool` | 12 / 27 | 53 |

`tests/` has none. Most uses are harmless: time constants and limits (`headerfollow`), or the functions with which a test registers a call or a job (`adminapi`). Q-05 to Q-07 are about the others.

**Run time.** One run of the whole suite with the Makefile's flags passed in 81.5 s, at a load of about 37 from other work. The Makefile says about 25 s on a quiet machine. So the times below are only good for comparing.

| Package | s | Test | s |
|---|---|---|---|
| `tests` | 70.6 | `TestFailedQueueStopsQueuingForThatPeerUntilRestart` | 23.4 |
| `nntp` | 58.2 | `TestRecoveryReusesArticleNumbersAfterMetadataRollback` | 22.1 |
| `pebblefs` | 18.9 | `TestFailedCycbuffWriteFailsTheBufferUntilRestart` | 18.8 |
| `cmd/gonn` | 18.0 | `TestPowerLoss` (`pebblefs`) | 18.5 |
| `admission` | 13.0 | `TestRepeatedFailuresFromOneAddressAreDelayedThenLockedOut` | 15.7 |
| `adminapi` | 11.1 | `TestFailuresForOneNameFromSeveralAddresses…` | 14.7 |

**Coverage** by the tests in `internal/` and `cmd/` alone (a second run, also all pass): 89.7 % of the statements. `cmd/gonn` has 66 %, because most of it is run by the daemon tests in `tests/`, which this number leaves out. Lowest after that: `withdrawal` 79 %, `metadata` 84 %, `storage` 86 %, `spool` 88 %.

## Findings

### Q-01 The formats on disk are checked only against the code's own constants
**Rank: high.** That no test holds a literal is confirmed; the effect is suspected.

- **Where:** `internal/spool/spool.go:37-46` (`GONNCYC1`, `GONNCUR1` to `3`, `GONNREC1`): none of these strings is in any test. `internal/spool/sync_test.go:285,334` compares with `cursorMagic` and builds the *old* cursor from `legacyCursorMagic`. The same holds for the keys and rows of `internal/articles/keys.go`, where `CheckRules` reads with the prefixes that the store writes with, and for the segments of `internal/peerqueue`.
- **Find it:** `grep -rn 'GONNCYC\|GONNCUR\|GONNREC' --include=*_test.go .` finds nothing.
- **Consequence:** somebody changes a constant, a key prefix or the order of the fields in a row. The tests write and read with the new code and stay green. After the update, a site in use cannot read its buffers, its article store or its queues.
- **Already fine:** `metadata` opens fixtures made by older versions (`tests/testdata/metadata-14.sql`, `metadata-15.sql`). External tests pin a few offsets of the buffer file. `headerfile` needs no fixture, because it is rebuilt by itself.
- **Proposal:** repair all. **Size: small.** One file per format, made by a release, that a test opens and reads: a cycbuff of 64 KiB, a small `articles.pebble`, one queue segment. This costs milliseconds. The owner should first confirm that these formats are promised across releases; I found no such promise in the documentation.

```go
// Before: old and new are both what the code says now.
copy(raw[:8], legacyCursorMagic)
...
if magic := newestCursorMagic(t, path); magic != cursorMagic {

// After: the file comes from a release.
buffer := openBuffer(t, copyOf(t, "testdata/v0.10.0.cycbuff"))
checkArticle(t, buffer, spool.Token{...}, []byte("the first article"))
```

### Q-02 Nothing runs the start files of the newsreader and the admin app
**Rank: high.** Confirmed that no test imports them.

- **Where:** `web/readers/src/main.tsx` (162 lines) and `web/admin/src/main.tsx` (41). The first is more than wiring: it stores drafts in `localStorage` (lines 24-34), passes keys to the app (116), asks before leaving with unsent text (96), handles going back (77, 88), and moves the focus after a click so that Space scrolls and does not press the button again (132-155).
- **Consequence:** the app's logic is well tested, but a key that no longer arrives, or a draft that is no longer saved, leaves all tests green.
- **Proposal:** repair all. **Size: small to medium.** `web/peers/src/main.test.ts` already shows how: put the page into happy-dom, `import("./main")`, play the server. Five or six cases are enough: a key opens an article, a key in a field does not, a draft survives a reload, leaving with unsent text asks, a click gives the focus back. What happy-dom cannot do (real scrolling, `:hover`) stays a named gap.

```ts
// Before: the app is asked directly; the listener is not run.
app.press({ key: "n", ... }, "none");

// After: as the browser does it.
await import("./main");
window.dispatchEvent(new KeyboardEvent("keydown", { key: "n", code: "KeyN" }));
await soon(() => expect(one("#article-title").textContent).toBe("The next article"));
```

### Q-03 A lost race is reported as a skip
**Rank: high.** Confirmed in the code. It did not happen in my runs.

- **Where:** `tests/ring_horizon_test.go:172`: `t.Skip("the wrap sweep cleared article 17 before large was retired")`. This is the only skip of this kind; the others are for a missing tool, IPv6, a taken port, root or a setting.
- **Related:** the flaky `…/wrap_sweep` in `future-work.md`. `ringFixture.sweep` (`tests/passive_drain_test.go:18`) stops the daemon and opens its storage in the test process. Parallel tests start children at that moment, and these inherit the lock.
- **Consequence:** on a slow machine the case is not tested, and the result says "ok". If the sweep ever became too eager, the test would hide that.
- **Proposal:** repair all. **Size: small to medium.** Both have the same cause: a test cannot say when the sweep runs. Move the sweep cases into `internal/storage`, where `NewWrapSweeper().Run` can be called without a daemon, and keep one daemon test for the way through. Failing that, make the lost race a failure.

```go
// Before
if _, found := f.reference(17); !found {
	t.Skip("the wrap sweep cleared article 17 before large was retired")
}
// After, in internal/storage: no sweep runs unless the test calls it.
retire(t, manager, "large")
wantReference(t, history, 17)
runSweep(t, manager)
wantCleared(t, history, 17)
```

### Q-04 The expected value comes from the table under test
**Rank: high for the first place, medium for the others.** Suspected.

- **Where:** `internal/pgpcontrol/verify_test.go:204` (`TestHashesAndVersions`) takes from `hashes` (`verify.go:38`) which hashes should be good. `internal/attention/attention_test.go:392` builds the wanted list from `kinds`. `internal/spamfilter/counts_test.go:46` computes the wanted number of evictions from the filter's own counters. I found these three by reading; I know of no search that finds all.
- **Consequence:** remove SHA-384 from the table, or add a hash that should not be accepted, and the test follows. Real messages and GnuPG fixtures protect the hashes that they use, but not the rest of the table. For `attention`, a kind that is deleted is missing in both lists.
- **Proposal:** repair all. **Size: small.**

```go
// Before
if _, known := hashes[hash]; known {
	want = Good
}
// After (RFC 4880 §9.4: MD5, SHA-1, SHA-256, -384, -512, -224)
if slices.Contains([]byte{1, 2, 8, 9, 10, 11}, hash) {
	want = Good
}
```

### Q-05 The tests of `cmd/gonn` build half a daemon
**Rank: medium.** Confirmed.

- **Where:** 24 literals `daemon{…}` in 14 test files, for example `cmd/gonn/journal_test.go:168` (and seven more there), `web_texts_test.go:60,87,103`, `web_admin_test.go:100,134`, `web_words_test.go:21,51`.
- **Find it:** `grep -n 'daemon{' cmd/gonn/*_test.go`.
- **Consequence:** each test knows which of the more than 40 fields its method happens to need. If a method takes a lock or a field more, tests of other behaviour panic. When `daemon` is split, these tests break though nothing a user sees has changed.
- **Proposal:** repair when touched, together with the split of `daemon`; not before. **Size: medium.** `daemon` has 135 methods. The journal is the best start, with eight literals.

```go
// Before
s := &daemon{journal: journalFunc(...)}
s.enter(t.Context(), control.ByCommand, req, "", "")
// After: the journal is a type of its own, and complete.
j := newJournal(journalFunc(...))
j.Enter(t.Context(), control.ByCommand, req, "", "")
```

### Q-06 Tests look at private state where an answer or a counter exists
**Rank: medium.** Confirmed that they do; that a refactoring would break them is suspected.

- **Where:** about ten files. `internal/controlkeys/controlkeys_test.go:153,207,287,300` (`set.keys`, 19 uses, though `List()` shows the same). `internal/spool/sync_test.go:60,74,91` (`buffer.cursor.generation`, `.reserved`). `internal/adminapi/jobs_test.go:127`, `frame_test.go:140`, `fixture_test.go:108` (`len(a.service.places)`). `internal/spamfilter/counts_test.go:67,72` (`f.evicted`, `f.setOf(…).find`). `internal/storage/storage_test.go` (takes `manager.mu` and calls the private steps of a retirement), `staged_test.go` (`manager.syncing = true`). `internal/spamrules` (`rules.rules[0].literals`).
- **Consequence:** another data structure breaks the tests though behaviour is the same. The storage tests can also set a state that callers never reach.
- **Proposal:** repair when touched. **Size: small each.** Where there is no answer to ask, as with the running requests of `adminapi`, a counter is useful to the operator too; `readerapi` has `Counters.Running`.

```go
// Before
if n := len(a.service.places); n != 0 {
	t.Errorf("a job has %d places", n)
}
// After: what the limit means for a caller.
for range runningLimit {
	a.startSlowCall(cookie)
}
a.expect(200, "", "GET", "jobs/1", "", cookie) // The job took no place.
```

### Q-07 Tests are tied to names in the source
**Rank: medium.** Confirmed.

- **Where:** `cmd/gonn/journal_test.go:45` parses `control.go` and collects the `case` clauses of three functions by name. `tests/wait_test.go:77` (`waitForGoroutine`) searches the stack dump for names such as `gonn/internal/storage.(*metabufRotation).store`; it has three uses, all in `tests/storage_retire_test.go:157,166,170`. The reading of source by `docsource` and `tests/parallel_test.go` is intended and fine.
- **Consequence:** renaming a method or moving a `case` makes them fail, or wait until the time limit. If the actions move to a fourth function, the first test reports missing actions that work. `waitForGoroutine` also forces its test to run alone (`tests/parallel_test.go:24`).
- **Proposal:** repair before the refactoring of `cmd/gonn`. **Size: small** for the first, once the actions are a table; **medium** for the second, which needs a stand-in that blocks at the right place.

```go
// Before: parse control.go, collect the case clauses of handle, handleLocked, ...
// After
for _, name := range control.ActionNames() {
	if _, found := actions[name]; !found {
		t.Errorf("the table has %s, which the daemon does not carry out", name)
	}
}
```

### Q-08 Short real sleeps show that nothing happens, and tight limits measure the machine
**Rank: medium.** Confirmed that they exist. None failed at a load of about 37.

- **Where, absence:** `internal/pebblefs/pebblefs_test.go:230,304,321,694,697,748,773`, `internal/spool/round_test.go:45,89`, `internal/articles/store_test.go:136` (`settle`), `tests/full_disk_test.go:451`.
- **Where, limits:** about 25 places. The tightest are `internal/faults/hash_test.go:85,116` (100 ms) and `internal/pebblefs/compactions_test.go:223` (500 ms).
- **Consequence:** on a busy machine the event that must not happen comes after the sleep, and the test passes wrongly. The tight limits fail in the other direction.
- **Proposal:** repair when touched. **Size: small each.** Use `synctest` where the code does no real I/O. `pebblefs` works on a file system made for tests, so try it there first. Give limits that only guard against a hang the usual long guard.

```go
// Before
time.Sleep(50 * time.Millisecond) // Fifty intervals of a flusher, had it started.
// After
synctest.Test(t, func(t *testing.T) {
	...
	time.Sleep(time.Hour) // Costs nothing.
	synctest.Wait()
```

### Q-09 Input from the network that no fuzz test reaches
**Rank: medium.** Confirmed by search; I know of no fault there.

- **Where:** there are fuzz tests in nine files (`articletext`, `spamrules`, `spamfilter`, `nntp` patterns, `pgpcontrol`, `headerfile`). There is none for `article.Parse` (`internal/article/article.go:57`), `nntpwire.ReadArticle` (`nntpwire.go:28`), `checkgroups.Parse` (`checkgroups.go:156`), `moderators.Parse`, or the scanner of nested comments in `internal/withdrawal/verify.go`. In that scanner, no test in `internal/` or `cmd/` reaches the branch for a backslash in a comment.
- **Consequence:** every article from a peer goes through the first two. An input that nobody thought of is found in use.
- **Proposal:** repair all. **Size: small.** One fuzz test each, with a property and not only "does not panic": what `ReadArticle` returns, written again, reads the same. In a normal run only the seeds are used, so the suite gets no slower. The security review should know of this list.

### Q-10 Conditions of many parts with one dump as the message
**Rank: low.** Confirmed: 170 places, 21 with six or more parts. By package: `tests` 49, `cmd/gonn` 17, `adminapi` 12, `admission` and `readerapi` 9 each.

- **Where:** the worst are `tests/output_json_test.go:179` (nine parts, `"peer status JSON = %s"`), `tests/reader_browse_test.go:79`, `tests/web_control_messages_test.go:124`, `internal/storage/staged_test.go:52`, `internal/site/web_test.go:128`.
- **Consequence:** the test fails for the right reason, but the reader has to find out which of nine parts was wrong.
- **Proposal:** repair when touched. **Size: small each.**

```go
// Before
if status.Name != "both" || status.Inbound == nil || !status.Inbound.Paused || ... {
	t.Errorf("peer status JSON = %s", output)
}
// After
want := peerStatus{Name: "both", Inbound: &flow{Paused: true}, ...}
if !reflect.DeepEqual(status, want) {
	t.Errorf("peer status = %+v; want %+v", status, want)
}
```

### Q-11 Long daemon tests with several behaviours each
**Rank: low.** Confirmed: 83 tests over 80 lines. The longest is `TestReaderPOSTInjectsOneCrosspostAndRejectsWholeInvalidSubmissions` (`tests/reader_post_test.go:20`, 328 lines), then `TestReaderServiceCredentialsAndLifecycle` (196) and `TestSpamHits` (191).

- **Consequence:** a failure early on hides the rest, and the name does not say what broke. Part of this is deliberate: starting a daemon costs time.
- **Proposal:** repair when touched. **Size: small each.** Keep one daemon, and give each behaviour a `t.Run` with a sentence as its name. Do not split into several daemons.

```go
// Before: one body of 328 lines
// After: one daemon
t.Run("a crosspost is stored once", ...)
t.Run("one unknown group refuses the whole post", ...)
```

### Q-12 The same helpers in several packages
**Rank: low.** Confirmed: 17 groups. `captureLog` or `logged` is there eleven times, and eight helpers are the same in `cmd/gonn` and `tests/` (`newCertificateFixture`, `readTLSFixture`, `pemFingerprint`, `daemonWait` and others).

- **Consequence:** a correction reaches one copy. Tests that swap the default logger cannot run in parallel; 63 lines do that.
- **Proposal:** the log helper: repair all, **small**, as one package `internal/logtest`. The others: repair when touched. Three lines may stay copied.

```go
// Before, eleven times
slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
// After
log := logtest.Capture(t)
```

### Q-13 Some names say something else, or nothing
**Rank: low.** Confirmed by reading; not counted. `TestInitAndSavesWriteVersion2` in `internal/site/version_test.go` checks version 3. Older tests are called `TestList`, `TestLoad`, `TestReaderXHDR`. Most newer names are sentences. **Proposal:** correct the first; the others when touched. **Size: small.** Before: `TestInitAndSavesWriteVersion2`; after: `TestInitAndSavesWriteTheNewestVersion`.

### Q-14 Tests wait out real lockouts
**Rank: low.** Confirmed. The two tests of `tests/login_throttle_test.go` took about 15 s each under load. `loginguard` tests the same rules with fake time. **Proposal:** leave. They run in parallel with others that take longer, so shortening them saves little. If the suite must get faster, begin with the restarts in the three slowest tests of the table.

### Q-15 Web tests choose elements by CSS class
**Rank: low.** Confirmed: about 570 selectors such as `one(".verdict")`. The classes of the newsreader are documented for themes and are thus a promise; those of the admin app are not. **Consequence:** a new class name in the admin app breaks tests. **Proposal:** leave the old ones. In new tests, choose by label, text or role. **Size:** none.

```ts
// Before
one("dialog .is-main").click();
// After
button("Save").click();
```

### Looked at, and not a finding
- **SQL in tests** (87 lines in about 20 files): nearly all of it makes a write fail, damages a file or holds a lock. There is no other way to do that.
- **Texts of the log** (287 `strings.Contains` on logs and output): `docs/reference` lists the messages and a test compares, so the text is a promise.
- **Statements that no test in the process runs** (1,722 blocks in `internal/`): I looked through the largest, not all. Most return an error of the disk or the database. One worth a test when touched: `internal/storage/lifecycle.go:35`, where a buffer is retired but the change to the next member fails. No test looks for its message.

## Good as it is, and worth copying

- **A healthy state, and one step to each side of each limit:** `internal/attention`, `TestEachItemOnBothSidesOfItsLimit`.
- **"All of them" tests** that cover a new entry without being changed: `internal/adminapi`, `TestEachCallIsGuarded`; `cmd/gonn`, `TestNoActionEntersAPassword`.
- **A simple model beside the real thing:** `internal/articles/articlestest`, with a test that the comparison finds faults (`TestFaultsAreFound`); `internal/junklist`, with a model of INN.
- **Damage at every byte:** `internal/peerqueue` cuts a segment at each place. `pebblefs` and `articles` lose power on a file system made for tests.
- **Fake time through the public interface:** `internal/headerfollow` (only `Search` and `Stats`), `internal/weblogin` (real HTTP in `synctest`).
- **Every change × every way to fail:** the table `changesOfStorage` in `internal/storage`.
- **Evidence from elsewhere:** the RFC's own key and lock in `internal/withdrawal`; real control messages and signatures by GnuPG in `internal/pgpcontrol`; published fingerprints in `internal/controlkeys`.
- **One set of examples for both sides:** the web tests get their answers from files that the Go tests make. If the server changes, both notice.
- **The whole page in a test:** `web/peers/src/main.test.ts`. `flow.test` in the newsreader reads as a series of keys.

## What was read

**Go.** At least five tests in every package (all where there are fewer), including `docs`, `tests/controlkeys` and `tests/prefill`; six of about 70 in `tests/conformance`; in `tests/`, about 14 chosen by a script and seven files in full or in part.

**The ten packages with the worst counts were not all read in full, as the task asked.** Read in full or nearly so:

- `attention`: both main files
- `adminapi`: jobs, calls, marks
- `spamfilter`: counts
- `headerfollow`: main file, faults
- `headerfile`: block
- `pgpcontrol`: join, and verify to about line 640
- `storage`: storage, unsynced, staged
- `spool`: sync
- `readerapi`: promises, half of limits
- `cmd/gonn`: journal, spam_web

Only samples were read of the rest of those packages, and of `nntp` and `management`. In `cmd/gonn` that is most of the 40 test files. The counts cover all of them.

**Web.** 14 test files and their helpers, most in part: admin (views, settings, loader, overview), newsreader (views, write, flow, built, theming), peers (main, subscription), shared (style rules, charts); and the start files of the newsreader and the admin app.

**Not run:** the load tests, `TestFullVolume`, `TestImage`, the conformance suite and the web tests. No trial changes and no mutation testing (step 3).

## For the refactoring review: what the tests say about the design

1. **`daemon` in `cmd/gonn` does too much:** more than 40 fields, two locks, 135 methods. Take out the journal, the spam pages (`spam_hits.go`, `spam_web.go`, `spam_try.go`), checkgroups and junk. Pure functions such as `pageOfHits` and `parseLogTime` belong in an internal package (Q-05).
2. **Actions are cases of a `switch` in three functions.** A table would make the parsing of source unnecessary (Q-07).
3. **Nobody outside `internal/storage` can start or hold a wrap sweep,** so tests race with it (Q-03).
4. **History, storage, outbound and admission can be put together only in `cmd/gonn`.** `retryTestServer` (`tests/outbound_retry_test.go:141`) does it again by hand. A constructor below `cmd/gonn` would serve both.
5. **`storage.Manager` has private steps that need its lock held.** The tests take the lock and call them (Q-06).
6. **The default logger is global,** which is why 63 lines swap it and those tests run alone. Pass a logger in.
7. **`syncDirectory` in `internal/sitefile` is a package variable** that tests swap. Pass it in.
8. **Missing answers:** the running requests of `adminapi`; how much of a buffer is reserved or not yet synced (`SyncStats` has only times and counts).
9. **`web/readers/src/main.tsx` holds rules for focus and keys.** They belong in a module that a test can import without starting the app (Q-02).

## Proposed page: rules for new tests

> # Writing tests for gonn
>
> A test fails when behaviour breaks, and only then.
>
> **What to test**
> - Go through what a caller sees: the exported function, the HTTP answer, the NNTP line, the command's output. Use a private name only for a limit or a time constant, or to register something. If you need more, the design may lack an answer: say so.
> - Write the expected value by hand, or take it from an RFC or another program. Never take it from the table or constant under test.
> - For each format on disk, keep a file made by a release, and read it.
> - When something is registered in a list (a call, an action, a message), let one test go through the whole list.
> - Code that reads input from the network gets a fuzz test with a property.
>
> **Where**
> - Test in the package if you can. Use a daemon test in `tests/` only for what needs the process: start, signals, restart, the way through all layers.
> - Leave a gap and name it rather than make the suite slow.
>
> **Time and order**
> - Use `testing/synctest`. Do not use a short real sleep to show that nothing happens.
> - Wait for a condition with `waitUntil`. A time limit only guards against a hang, so make it long.
> - A lost race is a failure, never a skip. Skip only for what the machine lacks.
> - Call `t.Parallel`. Do not swap globals.
>
> **How it reads**
> - The name is a sentence about behaviour. One behaviour per test, or one per `t.Run` if they share a daemon.
> - The message says what was got and what was wanted. Compare one whole value rather than nine fields.
> - Write stand-ins by hand, at the edge (disk, network, clock). No library for mocks or assertions.
> - Look for a helper before you copy one: `articlestest`, `submissiontest`, `keysourcetest`, `tests/wait_test.go`.
>
> **Web**
> - Take answers from the examples that the Go tests make.
> - Press keys and buttons as a reader does. Choose elements by label, text or role; by class only where `THEMING.md` promises the class.
