# Test review, step 3: trials

At `e597fcd7`, go on an 18-core Mac that other work kept busy (load 30 to 80), so times are upper bounds. Nothing was changed in the repository. IDs are for this file only.

**In short**

- 16 refactorings in five packages: 7 broke nothing, 9 stopped the package's tests from compiling, and one of the 7 made a test in `tests/` fail after 30 s although behaviour was the same. No other test failed. After the compile errors were repaired, all tests passed.
- Mutation testing, five packages, 110 s: 455 killed, 99 lived, 58 not covered, 5 ran into the time limit. By hand, 18 of the 99 are equivalent and 81 show a gap.
- Coverage did not predict it: `article` has 89% of statements and 73% of mutants killed; `peerflow` has 90% and 98%.

## Trial 1: do the tests stay valid?

Each was applied alone, built with `go build ./...`, and run with the tests of the package. "Test files" are those that no longer compile. Then the broken tests were adapted and run again. At the end all 16 together ran against `go test ./...`, `tests/` included.

| # | Package | Refactoring | Why behaviour is the same | Test files broken | Why |
|---|---|---|---|---|---|
| A1 | admission | Parameters of `runDailyExpiry` become a type `dailyRun` with a method | Same statements, parameters are read from fields | 1 (`schedule_test.go`) | Calls the unexported function |
| A2 | admission | Published settings move from `Service` into a struct of their own | Same fields under the same lock | 1 (`schedule_test.go:96`) | Reads the channel `a.expiryChanged` |
| A3 | admission | Five `everyMinute` limiters become one type with an array | Each kind keeps its own time; only the lock is shared, and held briefly | 0 | |
| O1 | outbound | `queues.open(peer, create bool)` becomes `find` and `findOrMake` | Same checks in the same order under the slot's lock | 1 (`service_test.go`, 4 places) | Calls `s.queues.open` |
| O2 | outbound | Two maps of `connectionLog` become one with a compound key | Same entries and limits; zero value still works | 0 | |
| O3 | outbound | `outboundArticleBytes` moves to `article` as `ForPeer` | Same function | 1 (`article_test.go`) | The test has to move with it |
| R1 | readerapi | A request holds its user's counts instead of looking them up | The entry stays until the user's last request leaves | 0 | |
| R2 | readerapi | `turns`: `sync.Map` becomes a map with a lock | One channel for each account, as before | 0 | |
| R3 | readerapi | `handle` and `handleUpTo` become one function with a limit | `handle` only passed `maxBody` on | 2 (`call_test.go`, `limits_test.go`) | They register calls of their own |
| S1 | storage | `syncing bool` becomes a channel that is nil without a sync | Set and cleared at the same places under `mu` | 3 (`own_buffer_test.go`, `staged_test.go`, `storage_test.go`) | They read or set `manager.syncing` |
| S2 | storage | Map of turns becomes a `sync.Map` | `LoadOrStore` gives one turn for each metabuf | 0 | |
| S3 | storage | `rotation.store` goes, `Manager.Store` has its loop | The loop moved up by one call | 0 | **But `TestFilingThatLostTheRaceWithRetirementRetries` in `tests/` fails**, see T-5 |
| H1 | headerfollow | `ask` moves from `Follower` to `questions` | Same loop, the file in use comes from a function | 2 (`headerfollow_test.go`, `rebuild_test.go`) | They call `f.ask` |
| H2 | headerfollow | Three test hooks in `Options` become one struct | Same functions called at the same places | 1 (`headerfollow_test.go`) | Sets the hooks |
| H3 | headerfollow | `troubled` and `from` become a struct | Two fields renamed | 0 | |
| H4 | headerfollow | Six intervals become fields of one variable | Same values | 4 of 4 | They wait by `lookEvery`, `tendEvery` and so on |

- Repair was small: H4 took 47 lines in four files, each other one 1 to 7 lines, O3 a move.
- One file that does not compile stops the whole package's tests, also those in the external test package. In `admission` that is 148 tests for one name.
- No in-package test failed at run time. The tests that reach inside mostly check behaviour, and only get at it through an unexported door.

**How many names the tests hold on to.** A type check of all packages counts uses of unexported functions, fields and constants in in-package tests: 590 names, 1,738 uses, in 125 of 367 test files and 30 of 65 packages. Most: `pgpcontrol` (67 names, 321 uses), `adminapi` (89, 304), `spamfilter` (44, 121), `attention` (51, 111), `headerfollow` (21, 101), `storage` (27, 96). None in, among others, `article`, `peerflow`, `peerqueue`, `loginguard` and `userdb`.

## Trial 2: do the tests fail?

gremlins 0.10.2, default mutators, `GOFLAGS=-mod=vendor`, `--tags gonnnosync --workers 4 --test-cpu 2 --test-map-workers 4 --timeout-min 10s --timeout-max 60s`, at most 20 minutes for each package, package tests only.

| Package | Statement coverage | Killed | Lived | Not covered | Time limit | Score | Wall time |
|---|---|---|---|---|---|---|---|
| peerflow | 90.2% | 45 | 1 | 2 | 0 | 97.8% | 9 s |
| peerqueue | 94.9% | 146 | 7 | 0 | 3 | 95.4% | 40 s |
| loginguard | 98.0% | 53 | 8 | 0 | 0 | 86.9% | 8 s |
| article | 89.0% | 191 | 70 | 21 | 2 | 73.2% | 47 s |
| withdrawal | 42.5% | 20 | 13 | 35 | 0 | 60.6% | 6 s |

The score is killed / (killed + lived); it leaves out what is not covered. With that, `withdrawal` is at 29%.

**Time limit, not counted as kills:** `article.go:156`, `article.go:221`, `segment.go:136` (two), `segment.go:172`. Each makes a loop endless or stops its progress.

### Survivors, sorted

| Package | Equivalent | Missing test | Asserts nothing useful |
|---|---|---|---|
| peerflow | 0 | 1 | 0 |
| peerqueue | 3 | 4 | 0 |
| loginguard | 4 | 4 | 0 |
| article | 11 | 59 | 0 |
| withdrawal | 0 | 12 | 1 |
| **All 99** | **18** | **80** | **1** |

**Equivalent**

- `article.go:71`: an article without a header is refused either way.
- `injection.go:187:16` (`>` to `>=`): no header line is empty. `injection.go:245:13` and `251`: a later check refuses the same names.
- `relay.go:37`, `41`: the offset is never 0. `relay.go:44` (two): only the capacity. `relay.go:74`, `82`: the next byte is a CR. `relay.go:102:12`: the check of the diagnostic returns the same.
- `loginguard.go:150` (0 stays 0), `180` (hashed or not, the key is the same for a name), `266` (an entry with count 0 instead of none), `368` (`min` follows).
- `peerqueue.go:189` (a segment may be one entry longer), `219` (numbers still differ, except for an empty broken segment), `segment.go:157` (nothing readable lies behind the size). These three are equivalent in practice, not strictly.

**Asserts nothing useful:** `verify.go:84`, see T-2.

**Missing test**

| Where | What nobody checks in the package |
|---|---|
| `article.go:279` (5), `283`, `286` (7), `296`, `298`, `306` (2), `310` | `ValidMessageID`: length, brackets, left part, domain literal, empty atoms, first character |
| `article.go:77`, `249`, `259`, `274` (2) | Bare LF at the end of the header; a bad first character in a Path entry; an address as diagnostic |
| `article.go:152` (2), `154`, `165`, `166` | `ValidMailboxList`: backslash at the end, unbalanced and joined comments |
| `injection.go:71`, `83`, `105` (3), `110`, `111`, `117`, `120`, `132`, `159`, `162`, `174` (2), `175` (2), `187` (5), `263` | `CompletePost` and `Inject`: which posts are refused, `Injection-Date`, cancels, folded fields |
| `injection.go:245` (2), `249` (3), `250` | Which site names can stand in a Message-ID |
| `relay.go:66`, `85`, `102:37` | No Path, a blank fold in Path, an article that another site relayed |
| `verify.go:22`, `47`, `48` (9), `49` | Which characters a cancel key may have |
| `log.go:21`, `23`, `loginguard.go:147`, `343` | See T-3; default lockout; an "ended" event for an address that was not locked |
| `peerqueue.go:254`, `329`, `333`, `segment.go:99` | A settled segment that cannot be deleted; a lone deferred entry that has expired; an error of `Take`; a foreign file in the directory |
| `flow.go:267` | A legacy session in transfer, while its peer becomes a login peer and then a legacy peer again: the mutant panics |

Not covered: all of `lock.go` that can be mutated (33) and `CancelTarget` in `withdrawal`; in `article` domain literals, private addresses as Message-ID, `.POSTED` in a post; in `peerflow` all of `Remove`.

### Do other tests notice?

Survivors and uncovered mutants were also run against the packages that use the code, and then against tests in `tests/` chosen by name (posts, cancels, `Supersedes`, transit, streaming, spam). `verify.go:47` was not run this way.

- Caught there: most of `CompletePost` and `Inject`, the key and lock basics, `Flow.Remove`.
- **Caught by nobody:** nearly all of `ValidMessageID`, `ValidMailboxList`, `BeforeRelay`, the site names, the 24-hour limit of post dates, folded fields, the finer rules of keys and locks, all four of `peerqueue`, `log.go:21` and `23`, `flow.go:267`.
- Kills of `verify.go:48` in `readerapi` depend on which characters a random key has. They are luck.

### Are the gaps cheap to close?

Tried in the copy: about 210 lines of tables, all green on the code as it is.

| Package | Score before | After | Not covered before | After | Test time |
|---|---|---|---|---|---|
| article | 73.2% | 92.9% | 21 | 0 | 0.16 s, as before |
| withdrawal | 60.6% | 100% | 35 | 0 | 0.15 s, as before |
| loginguard | 86.9% | 93.4% (the rest is equivalent) | 0 | 0 | 0.22 s, as before |

So the code is right today in all these cases; no bug was found. The tests are in [`trial-tests/`](trial-tests/) as raw material, with names and messages that would need work.

## Findings

### T-1 (high): the check of Message-IDs has no test of its own

- **Where:** `internal/article/article.go:278-303`; callers in `admission`, `readerapi`, `cmd/gonn`.
- **Evidence:** confirmed. With `!found && !validDotAtom(left)` instead of `||`, every bad left part passes, and all package tests and the chosen daemon tests are green. The same if `<a..b@c>` passes, or if an ID of exactly 250 octets is refused.
- **Consequence:** a slip here lets gonn take or refuse articles unlike other servers, and nobody notices.
- **Proposal:** one table for `ValidMessageID` with the limits. Also for `ValidMailboxList`, which decides on `Approved`: a backslash at its end is guarded by one untested condition against a panic. **Small.**

### T-2 (high): cancel locks and keys are hardly tested, and one test claims more than it checks

- **Where:** `internal/withdrawal/verify_test.go`, the package's only test; `lock.go`, `verify.go`.
- **Evidence:** confirmed. `TestRFC8315KeyAndNestedComments` stays green when nested comments are read wrongly (`depth--` at `verify.go:84`): the text that leaks out has no colon and is ignored. A key inside a nested comment then counts. No key with a wrong character is ever tried, and a valid `sha512` lock of a reader could be dropped unnoticed.
- **Consequence:** this decides who may withdraw an article.
- **Proposal:** put a real key inside the nested comment; tables for `ValidLocks`, `ValidKeys` and `CancelTarget`. **Small.**

### T-3 (high): two limits that keep a login name from crashing gonn are untested

- **Where:** `internal/loginguard/log.go:21,23`; reached with a name that a stranger sends (`nntp/session.go:260,274`, `weblogin.go:86,105`).
- **Evidence:** confirmed. With `>=` for `>`, a name of exactly 64 bytes panics; with `cut >= 0`, one of 65 or more continuation bytes does. All tests of six packages stay green with either. The code is right today.
- **Consequence:** an off-by-one here would let anybody cause a panic before login. Whether that ends the session or gonn was not tried.
- **Proposal:** two more calls in `TestLogFailureQuotesTheNameAndCutsItTo64Bytes`. **Small.**

### T-4 (high): rules for posts that nobody checks

- **Where:** `internal/article/injection.go:105,110,111,187`; `relay.go:102`.
- **Evidence:** confirmed. Green everywhere: a limit for post dates of 0 instead of 24 hours; a dropped field whose folded lines stay behind; `BeforeRelay` changing the Path of articles that another site relayed.
- **Consequence:** a reader whose clock is a little fast could not post; lines of a dropped `Cancel-Lock` would be attached to the field before it.
- **Proposal:** a table for `CompletePost`, one post with folded fields, one table for `BeforeRelay`. **Small.**

### T-5 (medium): a daemon test waits for the names of unexported functions

- **Where:** `tests/storage_retire_test.go:157,166,170`, `tests/article_store_test.go:27`, `waitForGoroutine` in `tests/wait_test.go:77`.
- **Evidence:** confirmed. With all 16 refactorings applied it failed three times out of three with "waited 30s for a goroutine in `gonn/internal/storage.(*metabufRotation).store`"; with only the new name in the test, it passes, and so it does on the unchanged code. The name comes from S3; S3 was not run alone against `tests/`. It is the only test that does this.
- **Consequence:** the compiler does not help, it costs 30 s, and it reads like a deadlock.
- **Proposal:** wait for something that can be seen, such as the shut gate, as `internal/storage/gate_test.go` does, and move the test there. Until then, let the message say that a name may have changed. **Medium.**

### T-6 (medium): in-package tests stop refactorings by names, not by behaviour

- **Where:** 9 of 16 trials; 125 test files. Worst by count: `pgpcontrol`, `adminapi`, `spamfilter`, `attention`, `headerfollow`, `storage`.
- **Evidence:** confirmed for five packages, counted for the others.
- **Consequence:** one name stops all tests of a package from compiling. But each repair took minutes, and no test gave a false failure inside a package.
- **Proposal:** no campaign. Repair when touched, and before a refactoring that is chosen, by one of these: use what is exported (`manager.syncing` could be a second `Sync` that is refused); or put all access in one `export_test.go`, so that one file changes. `admission` does the second already for two functions. Constants such as `lookEvery` may stay: they say what is meant, and a rename is mechanical. **Small for each package.**

### T-7 (low): paths of the peer queue for errors are unproven

- **Where:** `internal/peerqueue/peerqueue.go:254,329,333`, `segment.go:99`; `internal/peerflow/flow.go:267`.
- **Evidence:** confirmed that no test of `peerqueue`, `peerflow` or `outbound` notices. `Take` promises an error only if it has no entries, and that is never tried.
- **Proposal:** three cases for the queue, one for `Publish`. A unit test for `Flow.Remove`, which only `tests/` covers. **Small.**

### T-8 (low): `make mutate PKG=...` is worth having

- **Evidence:** 6 to 47 s for a package, on a busy machine. It found T-1, T-2, T-3 and T-4, which coverage had not shown: `loginguard` has 98%.
- **Proposal:** a target with the settings above, by hand only, for packages that parse or guard something. Not in `make check` or CI, and no threshold: 18 of 99 survivors were equivalent. For packages whose tests take long, such as `nntp`, it needs a time limit. **Small.**

## Not tried

- Mutation testing of other packages. `pgpcontrol`, `password`, `nntpwire`, `checkgroups` and `admission` would be next.
- gremlins' optional mutators, and `--confirm-kills` for kills by luck.
- The whole of `tests/` against each mutant; the tests were chosen by name, so "caught by nobody" has that limit.
- Refactorings across packages, of exported names, or in `web/`. gopls was not there; all was done by script.
- The race detector and Linux. A full run of `tests/` on the unchanged code; only the test of T-5 was compared.
