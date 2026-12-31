# Refactoring review: findings

Measured and read at `e597fcd7`. Nothing was changed. "Confirmed" means read in the code, or run where it says so. "Suspected" means that a step is missing. Sizes: small is below a day's ticket, medium is one ticket, large needs several.

The proposals change no behaviour, except where one says so. Those need a decision first.

## In short

- `cmd/gonn` has domain logic again, above all the spam desk (R-04). It came back with the web admin interface, because each control action needs a handler there (R-02).
- `internal/admission` is two modules in one package: filing, and the catalogue with its control messages (R-05).
- Login, limits and sessions are mostly shared or rightly apart. The frame around a JSON call is not: it is there twice and has drifted (R-03).
- `app.ts` is large and at rest (R-12). `internal/storage` is good as it is.

**Bugs or doubts found on the way,** for the coordinator:

1. `gonn spam show` leaves a zero-width space in the text and drops a direction mark without a trace. The browser and `gonn group control show` show both as `[U+200B]` and `[U+202E]` (R-01, run).
2. The web newsreader refuses the address `joe@intranet`, which gonn accepts, and takes `a..b@example.org`, which gonn refuses (R-09, run).

## Measurements

### Go, lines without tests

86,562 lines in all, with the packages that only support tests.

| Package | Files | Lines | Test lines | Commits since 12-16 | Since 12-27 |
|---|---:|---:|---:|---:|---:|
| `cmd/gonn` | 55 | 10,208 | 5,161 | 142 | 108 |
| `internal/admission` | 25 | 5,543 | 6,920 | 62 | 47 |
| `internal/readerapi` | 22 | 4,741 | 5,854 | 37 | 13 |
| `internal/storage` | 21 | 4,078 | 2,160 | 24 | 16 |
| `internal/management` | 16 | 4,025 | 4,538 | 61 | 43 |
| `internal/adminapi` | 24 | 4,015 | 4,224 | 60 | 60 |
| `internal/nntp` | 21 | 3,476 | 6,417 | 37 | 25 |
| `internal/site` | 13 | 3,096 | 2,851 | 35 | 16 |
| `internal/articles` | 10 | 2,834 | 3,205 | 30 | 3 |
| `internal/articletext` | 14 | 2,475 | 836 | | |
| `internal/outbound` | 11 | 2,260 | 3,192 | 21 | 5 |
| `internal/spamfilter` | 9 | 1,983 | 1,772 | 19 | 19 |
| `internal/reader` | 10 | 1,542 | 1,028 | 27 | 15 |
| `internal/headerfollow` | 2 | 1,392 | 1,969 | 11 | 11 |

An empty cell was not counted.

The others, as lines / test lines: pebblefs 1,998/3,332; tests/conformance 2,002/2,809; userdb 1,781/1,622; metadata 1,762/1,825; pgpcontrol 1,735/1,489; articlestest 1,435/187; headerfile 1,395/1,793; spamrules 1,209/790; controlkeys 1,074/1,001; metrichistory 1,028/666; peerqueue 924/1,566; article 911/803; faults 822/596; attention 814/711; spool 804/1,095; peers 780/710; control 745/373; handbooks 676/514; sitefile 660/815; counters 635/156; groups 632/464; spamstats 614/447; docsource 597/361; threads 592/546; checkgroups 573/590; submission 551/470; legacyaddr 481/548; admissionstate 457/570; loginguard 432/483; unknowngroups 419/545; moderators 402/432; submissiontest 395/0; peerflow 374/616; spamhits 373/308; junklist 340/245; apirecord 336/166; tests/prefill 327/185; admins 300/224; keysource 276/240; syncround 263/500; walsync 256/476; proposals 250/155; weblogin 244/181; publicdocs 242/192; postlimit 222/283; tests/controlkeys 181/174; withdrawal 169/19; searchlimit 167/127; keysourcetest 152/0; password 145/253; gate 136/121; doctable 121/42; writebatch 120/120; nntpwire 100/198; latency 99/144; web (embed) 93/0; disksync 84/42; webserver 77/223; listen 76/91; docs 36/148; `tests/` 0/27,381.

Largest files: `headerfollow.go` 1,343; `admission/control_message.go` 983; `articlestest/compare.go` 904; `site/table.go` 808; `site/site.go` 800; `cmd/gonn/daemon.go` 790; `admission/admission.go` 761; `spool.go` 752; `cmd/gonn/spam_hits.go` 646; `management/peers.go` 642.

### Web

39,431 lines with tests. The largest without tests: `readers/src/logic/app.ts` 2,506; `admin/src/pages/peer-settings.tsx` 695; `admin/src/app.css` 574; `readers/src/logic/search.ts` 509; `shared/charts/chart.ts` 482; `admin/src/pages/spam-rules.tsx` 439; `readers/src/app.css` 429; `admin/src/pages/storage-changes.tsx` 407; `readers/src/logic/write.ts` 406; `admin/src/pages/readers.tsx` 399.

### Duplicates, complexity, dead code

| Tool | Result |
|---|---|
| `dupl -t 50` | 97 lines of output. Real: the two frames (R-03), four file loaders, range parsing in `nntp` (R-13). The rest is cobra and the settings table |
| `jscpd`, 50 tokens, `web/` | 24 clones, 170 lines, 0.41 % |
| `gocyclo`, highest | `serveSiteWithCertificateChecks` 51, `daemon.handle` 45, `handleStructured` 43, `site.toVersion2` 42, `parseGroupChanges` 42, `prometheusText` 39, `site.Init` 38, `handleLocked` 35 |
| `gocognit`, highest | `deliverStreamingBatch` 70, `toVersion2` 67, `serveSiteWithCertificateChecks` 58, `site.Init` 56, `ParseKeyring` 52, `prometheusText` 48, `trySpamRulePart` 48 |
| `deadcode`, with and without the tags `gonnfaults`, `gonnnosync` | R-14 |
| `staticcheck` | One unused function in the product (`pgpcontrol/check.go:86`), the rest in tests |

### History

| File | Changes since 12-12 | Changes most often with (commits together) |
|---|---:|---|
| `cmd/gonn/daemon.go` | 99 | `management.go` 18, `admission.go` 13, `site.go` 13 |
| `cmd/gonn/control.go` | 70 | `control/actions.go` 15 of its 16, `control_message.go` 10 |
| `admission/admission.go` | 45 | `counters.go` 14 |
| `cmd/gonn/reload.go` | 44 | `site.go` 11 |
| `admission/control_message.go` | 35 | `cmd/gonn/groups.go` 11 |
| `management/metrics.go` | 34 | `counters.go` 19, and `stats.go` with `counters.go` 14 |
| `readers/src/logic/app.ts` | 24 | Only 4 after 2026-12-17 |

## Findings, most important first

### R-01 The article of a stranger is made visible in three ways, and they differ

- **Rank:** high. One rule in three places that already differ.
- **Where:** `internal/admission/control_details.go:230` (`showArticle`, `writeParts`, `visibleLine`); `cmd/gonn/spam_web.go:348` (`viewContent`, `collect`); `cmd/gonn/spam_hits.go:467` (`contentOf`, `safeField`). A fourth, for names only: `cmd/gonn/journal.go:155` (`printable`).
- **Evidence:** Confirmed by a throwaway test with one article through all three. Subject `cheap<U+200B>pills <U+202E>gpj.exe`:
  - `gonn group control show` and the browser show `cheap[U+200B]pills [U+202E]gpj.exe`.
  - `gonn spam show` leaves the zero-width space in place and drops the direction mark.

  `collect` has the cases for quote, signature and inner article of `writeParts` again, line for line. The limits differ too: characters in a line in one, bytes in all in another, 1 MiB in the third.
- **Consequence:** An operator who judges the same article in the terminal and in the browser sees two texts. A new kind of hidden character has to be handled twice, in `Unseen` and in `safe`. A change to how parts are shown has to be made in two or three places.
- **Proposal:** One deep module in `internal/articletext`: `Show(raw, limits) Shown`, with header, text, attachments and what was cut. All three callers use it. The limits and "show the lists of groups inside" are its options. `SafeLine` stays for single fields in tables. Size: medium.
- **Needs a decision:** `gonn spam show` would then print `[U+202E]`. That is a change of output.
- **Tests:** `admission/control_details_test.go`, `cmd/gonn/spam_web_test.go`, `spam_hits_test.go`, `tests/spam_web_test.go` and `articletext/visible_test.go` hold it. The four calls of `viewContent` in `spam_web_test.go` move to the new module. Only expectations for `spam show` would change.

### R-02 One control action is spread over three switches, two lists and strings by position

- **Rank:** high. Every feature for the operator touches it: `control.go` has 70 changes, the second most of all Go files.
- **Where:** `cmd/gonn/control.go:168` (`handleStructured`), `:337` (`handle`), `:462` (`handleLocked`), `:323` (`changesReaderPostPolicy`); `internal/control/actions.go`; the cobra commands; `internal/adminapi/*.go`; `web/admin/src/logic/actions.ts`.
- **Evidence:** Confirmed.
  - `peer.legacy.inbound.set` is named in the switch, in `actions.go`, twice in `adminapi/peer_settings.go`, in the command and in `actions.ts`.
  - Which switch an action is in decides who holds `daemon.mu`, and whether the reply is data or text. Nothing but the comments says so.
  - Arguments go by position as `[]string`. `adminapi/peer_settings.go:169` sends `"", "", ""` for what it does not set. 14 functions in `management`, 14 in `storage` and 22 in `admission` take `args []string`. So the parsing of a command line is part of the interface of the domain packages.
  - `adminapi/peers.go` decodes the reply of `stats` into a private struct with `open_connections`. A field renamed in `management` compiles and gives zeros.
- **Consequence:** A forgotten entry in `changesReaderPostPolicy` is a race with a post that is being filed, and no compiler sees it. The planned audit log and logins with a second factor bring more actions.
- **Proposal, two designs for the seam:**
  - **A. A table of typed actions.** `Action[In, Out]` has the name, the effect, whether it is long, which lock it needs, whether it holds posts, and `Run(ctx, In) (Out, error)`. The arguments by position are read and written in one place, from the description of `In` that `actions.go` has already. Commands and `adminapi` fill in the same `In`. Each family registers its actions from the package that owns the state. The three switches and `changesReaderPostPolicy` go.
  - **B. A handler for each family.** `peer.*`, `spam.*`, `storage.*` and so on each get a module with `Handle(ctx, action, args)`. The daemon chooses by the first word. It is less work, and `control.go` becomes short, but the strings by position and the four other places stay.
  - **Preferred: A, in steps.** First the lock, "holds posts" and the kind of reply go into `actions.go` (small, removes the three switches). Then typed input, one family at a time, beginning with `peer.*` and `spam.*`. B gives locality only in `cmd/gonn`; A gives it over all callers.
  - Names of actions stay as they are: the journal stores them. Size: large; the first step alone is small.
- **Tests:** `tests/control_test.go`, the other daemon tests and `adminapi/examples_test.go` hold it and survive. 14 test files in `cmd/gonn` build a `daemon{}` or call its handlers; they break step by step. `cmd/gonn/journal_test.go:80` checks that all actions are in the table, and that those which hold posts are changes. No test says which lock an action runs under, or that the list of those which hold posts is complete. **That gap has to be closed first,** with a table test over all actions.

### R-03 The frame around a JSON call is there twice, and has drifted

- **Rank:** high. The same rules in two places that already differ, and a second factor and counting of requests are planned for both.
- **Where:** `internal/adminapi/frame.go:372-573` and `errors.go`; `internal/readerapi/frame.go:122-335` and `errors.go`; the content type a third time in `internal/management/subscription_api.go:209`.
- **Evidence:** Confirmed. Alike: `none`, `nothing`, the `probe` for 404 and 405 (13 lines and three methods), `checkContentType`, `readJSON`, `sendJSON`, `RefuseUnavailable`, the answers to a refused login, the limits for a login and for a body, and the texts of about ten errors. What differs:

| | `adminapi` | `readerapi` |
|---|---|---|
| Origin | own `fromHere`, also for GET | `http.CrossOriginProtection` |
| `Content-Security-Policy`, `Cross-Origin-Resource-Policy` on JSON | set | not set |
| Requests counted | no | yes |
| An API error inside another error | is a fault | is sent |

  The first and the last are on purpose, and the comments say so. For the headers and the counting nothing says why.
- **Consequence:** A fix in one is easily missed in the other, and that is what happened with the headers. The monitoring review has to add counting twice.
- **Proposal:** A leaf package `internal/webapi` with the reading of a body, the sending of JSON, the 404/405 from the mux, the standard headers, and an error with status, code, text and Retry-After. Each interface keeps its registration, its sessions, its limits and its origin rule. Size: medium. The version `v1` does not change: codes and texts stay. Whether readers get the two headers is a decision of its own.
- **Stay apart:** the peers' interface answers with plain text, which `v1` promises. It can use the reading of a body and nothing else.
- **Tests:** `readerapi/frame_test.go`, `session_test.go`, `promises_test.go`, `record_test.go` hold it from outside the package and survive. The tests of `adminapi` are all inside the package; `frame_test.go` breaks where it names what moves.

### R-04 The spam desk is domain logic in `cmd/gonn`, with two implementations of list and show

- **Rank:** high. This is Finding 1 of the review of 2026-12-11 again, in the package with the most changes.
- **Where:** `cmd/gonn/spam_hits.go`, `spam_try.go`, `spam_web.go`, `spam_rules.go`, `own_buffer.go`, `spam.go`, `spam_rule_check.go`, `spam_checks.go`: about 2,600 lines. The same mixture, smaller: `junk.go`, `control_key_commands.go`, `journal.go`, `unknown.go`.
- **Evidence:** Confirmed.
  - Each file has the cobra command, the type of the reply, the method of the daemon and the logic.
  - `spam.list` (`listSpamHits`, `spam_hits.go:228`) and `spam.find` (`findSpamHits`, `spam_web.go:141`) both filter the hits and read sender and subject from the articles, each with its own parser of arguments. `spam.show` and `spam.view` are the same pair for one article.
  - `storedArticle` is in `spam_hits.go:327` and again, with other results for "not here", in `admission/control_details.go:218`.
- **Consequence:** Stages 2 and 3 of the spam filter add to these files. Nothing of it can be tested without a daemon.
- **Proposal:** A package `internal/spamdesk` above `admission` and `storage`. It owns the questions about hits, the view of an article, the try and the check of a rule, and the change of the rules with their file and lock. Its interface takes typed values. `cmd/gonn` keeps the commands and one line for each action. List and find become one query with two texts. Size: large. Best after R-01, and with the family `spam.*` of R-02.
- **Tests:** `tests/spam_*_test.go` and `tests/web_admin_spam_*_test.go` run the binary, hold it and survive. `cmd/gonn/spam_*_test.go` (7 files) move with the code.

### R-05 `internal/admission` has two modules in one package

- **Rank:** medium. It slows down stages 2 and 3 of the spam filter, which change the filing. The control messages have just been reworked and may now rest.
- **Where:** `internal/admission`. `control_message.go` (983 lines) is the extreme case: the group file, reload, three group commands, reading and checking a message, the list of pending ones and their text.
- **Evidence:** Confirmed by which fields of `Service` each file uses:

| Cluster | Files | State | Lines |
|---|---|---|---:|
| Filing | `admission`, `post`, `spam`, `withdrawal`, `junk`, `own_group`, `expiry`, `schedule`, … | `history`, `storage`, `delivery`, `inbound`, `pending`, `spam*`, `settingsMu` | 1,972 |
| Catalogue and control messages | `control_*`, `checkgroups*`, `group_*`, `unknown_*`, `newgroup_description`, `pattern_trial` | `groupsMu`, `groups`, `carried`, `hierarchies`, `controls`, `unknown`, `maxPending` | 3,571 |

  They meet in few places: filing asks for the catalogue, has a control message checked before it files and hands it over afterwards. The other way, the catalogue reads a stored article. `Service` has about 55 exported methods.
- **Consequence:** Who changes the filing has to read past twice as much code that is about something else. `fileArticle` takes eight parameters, one of them the checked control message.
- **Proposal, two designs:**
  - **A. A package `internal/catalogue`** below `admission`. It owns `groupsMu`, the group file, the pending control messages and the unknown groups. `admission` sees a small interface: `Snapshot()`, `Check(message)` before filing, `Take(checked)` after it. The catalogue gets a function that reads an article. `tests/layering_test.go` gets the new layer.
  - **B. Two types in the same package,** `catalogue` and `filer`, behind a thin `Service`. All callers and tests stay.
  - **Preferred: A, by way of B.** B alone is an internal seam that nobody enforces: every file can still reach every field. As a first step it is cheap, and shows whether the interface is as small as it looks. Size: large (B medium, then the move small).
- **Load check:** `make load` and `make relay-load`. This is on the path of an article.
- **Tests:** 29 of 32 test files are outside the package and go through `admission.New`. They survive B. With A, those for `control_*`, `checkgroups*`, `group_*` and `unknown_*` move, and their calls get another receiver. `tests/pending_controls_test.go` and `tests/control_*_test.go` survive both.

### R-06 The files of a site are loaded and published twice, at the start and at a reload

- **Rank:** medium. `daemon.go` has the most changes of all Go files (99), and `reload.go` 44.
- **Where:** `cmd/gonn/daemon.go:264` (`serveSiteWithCertificateChecks`, about 380 lines, complexity 51), `:312-341`; `cmd/gonn/reload.go:270-365`; the struct `daemon` at `daemon.go:157` with about 50 fields and 100 lines on the order of locks.
- **Evidence:** Confirmed. Reader accounts, admins, moderators, control keys, junk list, spam rules and peers are loaded one after the other in both places. Each has a field, an entry in the comment on locks, and its own way of being published. `daemon.mu` guards eleven of these fields, which have nothing to do with each other.
- **Consequence:** A new file is six changes. One that is forgotten in `reload` shows only when somebody edits it by hand.
- **Proposal:** A module `siteFiles` with `load(dir, current)`, which returns all of them or an error, and `publish`. The start and the reload both use it. The start itself becomes four functions: files, stores, services, listeners, each of which returns how to close what it opened. Then each file that is changed by its own commands gets an owner with its own lock, as `admins.Registry` has already. Size: medium for `siteFiles`, medium for the rest.
- **Tests:** `tests/reload_failure_test.go` and the other daemon tests hold it and survive. The `daemon{}` in 14 test files of `cmd/gonn` breaks.

### R-07 Each number is written by hand in four lists

- **Rank:** medium. Metrics for each inbound peer are planned, and the monitoring review will add numbers.
- **Where:** `internal/counters/counters.go:222` (`Snapshot`); `internal/management/metrics.go:38` and `:129` (`countersInMemory`, `prometheusText`, 200 lines); `internal/management/stats.go:256` and `:406` (`countersOf`, `Text`); `internal/management/history.go:41` (`historyReadings`).
- **Evidence:** Confirmed. `counters.go` and `metrics.go` changed together in 19 commits, `counters.go` and `stats.go` in 14. The lists are not the same: hits of the spam filter by peer and check are in Prometheus, while `gonn stats` has only their sum.
- **Consequence:** A number is easily missing in one of them, and nothing says whether that is meant.
- **Proposal:** A table in `management`: name, help, kind, labels, a function that reads it from the snapshot, and where it is shown. Prometheus and the history are written from it. The JSON of `gonn stats` stays a struct, since it is an interface of its own, and a test compares it with the table. Size: medium.
- **Tests:** `management/stats_golden_test.go` and `metrics_test.go` hold the text exactly and survive.

### R-08 `internal/management` has four responsibilities

- **Rank:** medium. 43 commits since 12-27, and passwords in the web change the logins of peers here.
- **Where:** `internal/management`: listeners and apps (`management.go`, `app.go`); the peers' interface (`subscription_api.go`, `statistics_api.go`, `refusal.go`); the files of peers and the commands on them (`peers.go`, `legacy_peers.go`, `subscription.go`: 1,145 lines); numbers (`metrics*.go`, `stats.go`, `history.go`, `overview.go`).
- **Evidence:** Confirmed. `Options` (`management.go:63`) has about 28 fields. Five of them, `AdminContext`, `AdminAct`, `AdminSite`, `AdminConnected` and `AdminAttention`, only pass through to `adminapi`: a shallow part. `cmd/gonn` calls `LoadPeerRegistry`, `SavePeer`, `OutboundPeer(registry, args)` and others, which need no server. In the peers' interface, `servePeerSubscription` and `servePeerStatistics` both check name, login and right.
- **Consequence:** The name says little about where something is. Whoever changes a peer's file works in the package of the web server.
- **Proposal:** Move the files of peers and the changes to them into `internal/peers`, or into a package `internal/peerfiles` if `peers` is to stay without a disk. `adminapi` is built in `cmd/gonn` and handed over as an `http.Handler`. One function for name, login and right. The numbers may stay. Size: medium.
- **Tests:** `management/peers_test.go`, `legacy_peers_test.go`, `unloaded_edits_test.go` move with it. `subscription_api_test.go`, `promises_test.go` and `record_test.go` survive.

### R-09 Rules of gonn are written again in TypeScript, and one already differs

- **Rank:** medium. One pair differs, but the server checks again in each case.
- **Where and evidence:**

| Rule | Go | TypeScript | Held together by |
|---|---|---|---|
| Address for posts | `readerapi/settings.go:30` | `readers/src/logic/write.ts:332` | nothing. **They differ** (run in both): `joe@intranet` is good in Go only; `a..b@example.org`, `.a@example.org` and `joe@-x.example.org` in TypeScript only |
| Name of a peer | `peers/registry.go:397` | `admin/src/logic/peers.ts:125` and `peers/src/connection.ts:18` | nothing found; equal today |
| Name of a reader | `password.go:135` | `admin/src/logic/readers.ts:44` | nothing found; equal today |
| Name of a group | `groups/catalogue.go:136` | `admin/src/logic/groups.ts:44` | nothing found; equal today |
| Name of a buffer | `storage/rules.go:249` | `admin/src/logic/storage.ts:122` | nothing found; equal today, but for the reserved name `trash` |
| "10,000 hits, 30 days, at most 100" | `spamhits/hits.go:25-29` | text in `admin/src/pages/spam-hits.tsx:86` | nothing found |
| What is visible | `articletext/visible.go` | `admin/src/logic/control.ts` | `testdata/visible.json`, in both |
| Words of actions, `removalText` | `control`, `admission` | `actions.ts`, `groups.ts` | a test |

- **Consequence:** A reader on a site with a short host name cannot post from the browser. The others wait for the first change.
- **Proposal:** Do as with `visible.json`: one file of good and bad examples for each rule, read by the tests of both sides. The limits of the hits come with the answer. Do not generate code. Size: small. Changing the rule for addresses is a bug fix, and belongs outside the refactoring.
- **Tests:** `write.test.ts`, `small.test.ts` and `readerapi/settings_test.go` survive.

### R-10 Domain packages take the words of a command line

- **Rank:** medium, and part of R-02. It is separate because it can be done one package at a time.
- **Where:** `reader/accounts.go:241` and `admins/admins.go:115` (`Change(dir, action, args)`); `management/peers.go:279-642`; `storage/buffer_commands.go` and `rules.go`; `admission/control_message.go`.
- **Evidence:** Confirmed. `Change` of readers is one function for eight actions: it counts arguments by action, and then asks four times which action it is. `Change` of admins is the same function for six actions, with the same order of steps. In `storage`, `args []string` goes down to private functions (`shutGate`, `clearBuffer`), which take `args[0]`.
- **Consequence:** A wrong order of arguments compiles. The rule "at most so many arguments" is in the domain.
- **Proposal:** Methods with typed parameters: `Add(name, groups, moderates, password)`, `SetLimits(name, limits)`. What both kinds of accounts share, the check for edits that are not loaded and the saving, is one private step in each; do not merge the packages, whose accounts differ on purpose. Size: small for each package.
- **Tests:** The tests of `reader`, `admins` and `storage` call `Change` and the commands with strings. They would break and are easy to translate.

### R-11 `headerfollow.go` has a second responsibility: the directories on disk

- **Rank:** low. All commits to it are from the two days in which it was built, and none of the planned work changes it.
- **Where:** `internal/headerfollow/headerfollow.go:787-1010` and `:1258-1325`.
- **Evidence:** Confirmed. The first responsibility is when to do what: `run`, `step`, `follow`, `build`, `failed`. The second is which directory is whole: `begin`, `replace`, `tidy`, `drop`, `recover`, `move`, `remove`, `remember`, `recall`, with the suffixes `.new`, `.old` and `.removing`. The two share the fields `untidy`, `neglected`, `repaired` and `renewed`. The interface of the package is small and deep, and no caller sees any of this.
- **Proposal:** A private type `places` in its own file for the second. `step` then loses its housekeeping, and the crash cases can be tested without a goroutine. Only when something is to be changed here anyway. Size: small.
- **Tests:** The four test files are inside the package, and use the hooks `moved`, `removeAll` and `syncDirectory` of `Options`. They survive if the hooks stay there.

### R-12 `app.ts` is one class for the whole web newsreader

- **Rank:** low. It is the largest file, but only 4 commits touched it after 2026-12-17. It rises to medium if readers get a second factor or registration.
- **Where:** `web/readers/src/logic/app.ts` (2,506 lines, about 170 members, a `State` of about 40 fields).
- **Evidence:** Confirmed. About 25 modules were already cut out. Seven of them (`write`, `search`, `later`, `rules`, `catchup`, `popup` and `intro`) work on the whole `App`: `write.closeWriting(this)`, `searching.stop(this)`. So they are files, and not modules with an interface. `goText` and `goOn` go through all screens twice, and have to agree. `run` has four further switches over the same commands. In `connected`, `arrived` and `undo`, each new screen needs a case.
- **Consequence:** A new screen is a change in about six switches.
- **Proposal, two designs:**
  - **A. A screen as a module.** `Screen` has `arrive`, `leave`, `run(command)`, `goText`, `goOn`, `backText` and `reconnected`. There is one for each of the groups, menu, article, later, search, rules, catching up and writing. `App` keeps the session, the connection, the place, the messages, and the marks with their undo. Search is nearly in this form already.
  - **B. A pure core.** `update(state, event) → [state, effects]`. All switches become one, undo is free, and tests need no fake server. Everything has to be rewritten, and the order of marks, answers and logins, which `Line` and `Outbox` now keep, has to be expressed again.
  - **Preferred: A.** It goes one screen at a time, and each step leaves the app whole. B costs more than a file at rest is worth. Size: large; each screen small. Begin only when a new screen is planned.
- **Tests:** Good. The tests go through `testApp` with `app.press`, `app.state`, `app.goText` and `app.screen`, and only one looks at `app.mine`. They survive A if `State` keeps its form. With B nearly all break.

### R-13 Small duplicates

- **Rank:** low. Each is small, and each is at rest. Confirmed.

| Where | What | Proposal |
|---|---|---|
| `management/peers.go:63` | `ReadPeer` reads a private YAML file as `sitefile.ReadPrivateYAML` does; the same check of the mode in `:494` | Use `sitefile`. The texts of errors must stay |
| 24 places in 20 files | `bytes.Cut(raw, "\r\n\r\n")` | `article.Split(raw) (header, body, ok)`. Used while filing too, so `make load` |
| `nntp/hdr.go:43`, `nntp/overview.go:57` | Range, group, current number, and the freeze at the high-water mark | One `readerNumbers(ctx, view, args)`. The differing replies stay with the caller |
| `web/admin/src/logic/`: `app.ts:80`, `edit.ts:36`, `jobs.ts:52`, `journal.ts:75`, `loader.ts:31`, `trial.ts:20`, `unknown.ts:117` | `listeners` with `subscribe` and mostly `set`, seven times, and once more in `web/readers/src/logic/app.ts:213` | A small class `Store<S>` in `web/shared`, where `useApp` already names its interface |
| `web/peers/src/statistics.ts:93`, `web/admin/src/logic/plans.ts:6` | The same note under the charts | Leave, or move to `shared/charts` |

- **Size:** small, together. **Tests:** `management/peers_test.go`, `nntp`'s external tests, `loader.test.ts` and `journal.test.ts` hold them and survive.

### R-14 Dead code, and code for stores that no release has written

- **Rank:** low.
- **Evidence:**
  - **Dead, confirmed:** `pgpcontrol/check.go:86` `printable`.
  - **Pending messages in `groups.yaml`, confirmed:** `ControlMessage`, `Pending`, `validateGroupControlMessages`, `MovePendingControls` (`admission/control_message.go:36-50`, `:110-130`, `:192-225`; `daemon.go:373`). gonn stopped writing them on 2026-12-14. `v0.1.0` is of 2026-12-17 and has the move already. Part of the type is still used to read new messages and stays.
  - **Used by tests only, confirmed by `deadcode`:** `confirm.go` `withTerminal`; `admissionstate` `Kind.String` and `StoreKind.String`; `control.ActionNames`; `control.Call`; `headerfile` `author` and `subject`; `metadata.Open`; `peerqueue.Read`; `spool.Open`; `storage.Fixed`. `control.Call` is nearly the `callControl` of `control.go`.
  - **Suspected:** `cmd/gonn/old_metadata.go` explains a very old schema. Which release last had it was not checked.
- **Proposal:** Delete the first two. A site that has `pending:` then gets an error for an unknown key, so look at the installed one first. Of the third, keep what makes tests simple, and move it to `export_test.go` where only one package needs it. Size: small.
- **Tests:** Those for `MovePendingControls` go.

### R-15 One thing, several names

- **Rank:** low. Confirmed.

| Thing | Names |
|---|---|
| A reader's account | `gonn reader`, action `user.*`, directory `nnrp`, URL `/reader-accounts` |
| A control message for groups | `gonn group control`, action `controlmsg.*`, URL `/control-messages`; in code `groupControl`, "pending control", `ControlMessage` |
| The interface of peers | "management" in code and settings, "peers' interface" in the handbooks |
| Looking at an article | `spam.show` and `spam.view`, `storedArticle` twice with different results |

- **Consequence:** Searching for a feature needs all its names.
- **Proposal:** No renaming of actions, settings or files: the journal, `site.yaml` and the disk have them. A short glossary in the developer documents, and new code goes by it. The last row goes with R-01 and R-04. Size: small.

## Proposed order

1. R-09 (examples) and the first step of R-02: small, and both guard what comes after.
2. R-01, then R-03. The monitoring review gains from R-03.
3. R-04 together with the family `spam.*` of R-02, before stage 2 of the spam filter.
4. R-05, before stage 3. R-06 and R-07 when they fit.
5. R-08 and R-10 before passwords in the web.
6. R-11 to R-15 only along the way.

## Duplicates that should stay apart

| What | Why |
|---|---|
| Sessions of readers (on disk, for weeks) and of admins (in memory) | They end for different reasons, and that is a decision |
| Bodies of errors of the peers' interface, and of the other two | `v1` promises plain text |
| Limits: a place per user for readers, a few places in all for admins | Different dangers: many strangers, and a few trusted people |
| `Visible` in Go and TypeScript | Both are needed, and one file of examples tests both |
| Accounts of readers and of admins | They look alike, but have other fields, other marks, and other rules for names |
| Entries of `site/table.go` | A table, not code. It reads well because it repeats |
| Four loaders of small files (`junklist`, `moderators`, `motd`, `spamrules`) | About ten lines each, with their own limits and texts |
| Get or make a slot under a lock (`outbound/queue.go:59`, `storage/sequential.go:71`) | Six lines, and different lifetimes |
| Cobra commands that look alike | The words differ, and those are the content |
| `login` in the two apps (`admin/app.ts`, `readers/app.ts`) | Ten equal lines. What follows differs: drafts and marks of the last user in one, the build in the other. The form and the waiting time are shared already |
| `placeOf` and `hashOf` in the two apps | A closed list of screens in one, patterns with parameters in the other |
| `responseError` of the peers' app, and `ApiError` | It answers to the plain text of `v1` |

## Good as it is

- **`internal/storage`** (4,078 lines). It grew by the plan, the staged changes and the own buffers, and all of that is about one thing: which buffers there are, and which is next. `Store`, `ReadArticle`, `Active` and `Sync` hide a lot. The published snapshot means that filing never waits for a change. `metrics.go` (501) is the only part one could take out, and it needs the private state. What is wrong is only the strings of its commands (R-10).
- **`internal/readerapi`** (4,741 lines). One file for each kind of call, registration with types, and a record that is tested. Only the frame is to be shared (R-03).
- **`internal/adminapi`** beyond its frame. `act`, `do`, `changes` and the marks are a deep module: a call is one line. That it runs the actions of the commands ([ADR 0002](../../2026-12-30-web-admin/adr/0002-the-web-runs-the-actions-of-the-commands.md)) is what prevents a second set of rules.
- **Reload:** prepare, commit, discard. A failed reload changes nothing.
- **`weblogin`, `loginguard`, `webserver`:** what is dangerous about a login is there once for all three interfaces.
- **The layering.** The test lists each package, and no import goes against it. New packages from this review need an entry.
- **`internal/articles` with `pebblefs`:** 3 commits since 12-27, and nobody above it knows of Pebble.
- **`web/shared`:** 0.41 % of clones over all apps says that the sharing works.
- **`site.toVersion2`** (complexity 42). It is long because the old version is. It never changes again, and goes with version 1.

## Not looked at

- Read only by name and number: `outbound` (with `deliverStreamingBatch`, the highest cognitive complexity of all), `userdb`, `articles`, `pebblefs`, `headerfile`, `spamfilter`, `pgpcontrol` (with `ParseKeyring`), `controlkeys`, `metrichistory`, `attention`, `threads`. No finding here does not mean that they are good.
- Read in part: `nntp`, `site`, `readerapi`'s menu and search, `cmd/gonn/junk.go`, `unknown*.go`, `journal.go`, and the pages of the admin app. `peer-settings.tsx` (695 lines) and the style sheets were only measured.
- "Nothing found" in R-09 comes from a search for shared files and comments, and not from reading each test.
- No test suite and no load check was run. The only code that ran was the throwaway tests for R-01 and R-09, which are deleted.

## For the test review

**Tests that would break:**

| Finding | Tests |
|---|---|
| R-01 | `cmd/gonn/spam_web_test.go` (calls `viewContent`); expectations of `spam show` |
| R-02, R-06 | 14 files in `cmd/gonn` with a `daemon{}`: `config_commands`, `control_check`, `control_key_web`, `group_show`, `journal`, `spam_rule_check`, `spam_try_job`, `storage_check`, `storage_plan`, `unknown`, `web_admin`, `web_settings`, `web_texts`, `web_words` |
| R-03 | `adminapi/frame_test.go` |
| R-04 | `cmd/gonn/spam_*_test.go` (7 files; they move) |
| R-05, design A | In `admission`: `control_*`, `checkgroups*`, `applied_checkgroups`, `group_*`, `unknown_*`, `pattern_trial` (they move) |
| R-08 | `management/peers_test.go`, `legacy_peers_test.go`, `unloaded_edits_test.go` (they move) |
| R-10 | Tests of `reader`, `admins`, `storage` and `management` that pass strings by position |
| R-12, design B | Nearly all of `web/readers/src/logic/*.test.ts` |
| R-14 | Tests of `MovePendingControls`, and of the functions that only tests use |

**Gaps:** nothing tests under which lock an action runs, or that `changesReaderPostPolicy` is complete; `journal_test.go:80` checks only what is in it (R-02). Nothing holds the rules of R-09 together.

**All tests of `adminapi`, `storage` and `headerfollow` are inside their packages.** That ties them to private names.

**Found by the tools in tests:** `tests/transit_test.go:131` `getTransitCapabilities` and `management/statistics_test.go:22` `readHistory` are unused, as are some fields in the test of `apirecord`; `counters_test.go:68` compares an expression with itself (SA4000); `fault_hooks_test.go:171` has a value that is never used (SA4006).
