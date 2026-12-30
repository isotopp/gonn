```mermaid
flowchart TB
  T01["T-01: Action table and journal"]
  T02["T-02: Admin accounts"]
  T03["T-03: /admin/, login, calls"]
  T04["T-04: History of metrics"]
  T05["T-05: What needs attention"]
  T06["T-06: The app's frame"]
  T07["T-07: Overview page"]
  T08["T-08: Metrics pages"]
  T09["T-09: Journal page"]
  T10["T-10: Handbook, load, security review"]
  T11["T-11: Welcome page in two parts"]
  T12["T-12: Statistics for peers"]
  T01 --> T02
  T02 --> T03
  T03 --> T05
  T03 --> T06
  T05 --> T07
  T06 --> T07
  T04 --> T08
  T06 --> T08
  T06 --> T09
  T07 --> T10
  T08 --> T10
  T09 --> T10
  T11 --> T10
  T08 --> T12
  T12 --> T10

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07,T08,T09,T10,T11,T12 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Action table and journal](#t-01) | US-03 | none | `19171861` |
| 🟢 [T-02: Admin accounts](#t-02) | US-01 | [T-01](#t-01) | `54d8bd2f` |
| 🟢 [T-03: `/admin/`, login, calls](#t-03) | US-01, US-02 | [T-02](#t-02) | `4821dc41` |
| 🟢 [T-04: History of metrics](#t-04) | US-05 | none | `e1ddb44a` |
| 🟢 [T-05: What needs attention](#t-05) | US-04 | [T-03](#t-03) | `d9d03cc7` |
| 🟢 [T-06: The app's frame](#t-06) | US-06 | [T-03](#t-03) | `5aa43f95` |
| 🟢 [T-07: Overview page](#t-07) | US-04 | [T-05](#t-05), [T-06](#t-06) | `c3679112` |
| 🟢 [T-08: Metrics pages](#t-08) | US-05 | [T-04](#t-04), [T-06](#t-06) | `e1b07993` |
| 🟢 [T-09: Journal page](#t-09) | US-03 | [T-06](#t-06) | `d1a7dd3b` |
| 🟢 [T-10: Handbook, load, security review](#t-10) | US-07 | [T-07](#t-07), [T-08](#t-08), [T-09](#t-09), [T-11](#t-11), [T-12](#t-12) | `7bf1f4f7`, `06fbf18f` |
| 🟢 [T-11: Welcome page in two parts](#t-11) | US-08 | none | `95232ee9` |
| 🟢 [T-12: Statistics for peers](#t-12) | US-09 | [T-08](#t-08) | `517de90c` |

Status: approved by the operator on 2026-12-30. The stories are in [`user-stories.md`](user-stories.md), the decisions in [`adr/`](adr/).

## Integration

- Branch `epic/web-admin`, started from `93b289c8` (code of `v0.7.0`). One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass, and `make check` and, if it touches `web/`, `make web-test` pass on the merged result. Tests are package tests where possible, with a clock of their own and the cheap password check of the present seams.
- Each ticket leaves a report in `reports/`, committed on its branch. It updates the references that the docs tests compare with the code; T-10 writes the handbook.
- **Side by side:** T-04 and T-11 from the start; T-05 and T-06; then T-07, T-08 and T-09; T-12 after T-08.
- **Shared code:** T-01 and the spam filter both change the schema of `metadata.sqlite`. Whoever merges second takes the next number. T-03 and T-04 both add to the daemon's start and the settings. T-07 to T-09 each rebuild `web/dist`: resolve a conflict there by building again, never by hand.

<a id="t-01"></a>

### T-01: Action table and journal

- One table names every control action with: reads or changes, which argument is the thing it is about, which arguments are secret, and whether it is long (`LongAction` moves there). An action that is not in the table is refused, and a test goes through all of them.
- The daemon's `respond` takes who asks beside the request. The socket cannot say it for itself: it is always `command`.
- A changing action is entered after it ran, also if it failed, with the error. Text is cut to 1 KiB. Bulk input is entered as a count and the first 20 names.
- The journal is a table in `metadata.sqlite`, with the schema migrated, and holds 10,000 entries. It is written outside the daemon's mutex. A failure is logged and changes nothing in the reply.
- Each entry has a log line `site changed` with `by`, `action`, `about` and `result`. Values are quoted as in the login lines.
- `gonn admin log [--by <name>] [--about <thing>] [--limit 50] [--output json]`, latest first.

Evidence: the test over all actions, which gives each secret argument a marker and looks for it in the journal and the log; the limit; a journal that cannot be written; a daemon test with a command and `gonn admin log`.

<a id="t-02"></a>

### T-02: Admin accounts

- `admins.yaml` in the site directory: name, verifier, access (`full` or `read-only`), disabled, and a mark that changes with the password. It must be private, or gonn refuses it, as with `readers.yaml`. Comments survive a save.
- `gonn admin add <name> [--read-only]`, `rotate`, `access <name> <full|read-only>`, `enable`, `disable`, `remove` (asks) and `list` (`--output json`), with `--password-file` as for readers. What reader accounts and these have in common is written once.
- `gonn reload` reads the file with all others, all or nothing.
- The setting `web.admin`, off by default, is in the settings table, and a new site has it in `site.yaml`. It does nothing until T-03.

Evidence: package tests for the file, command tests, a reload with a broken file.

<a id="t-03"></a>

### T-03: `/admin/`, login, calls

- `internal/management` serves the app at `/admin/v1/`, to which `/admin/` leads, and the calls below `/admin/api/`, while `web.admin` is on. This works like `web.readers`, and the welcome page gets its entry.
- `internal/adminapi`, in the layer of `readerapi`: one place registers a call, with its method, path, the access it needs, its input and its action. **A call that says nothing needs full access.** It checks session, access, origin, `Content-Type` and body size (1 MiB), refuses unknown fields, and limits the requests that run at once (16). Errors have a `code` and a text. Too little access is `403` `read_only`. A refusal of an action is `422` `refused` with the words of the command; a fault is `500`, with its cause only in the log.
- An action that has begun does not end with the request.
- `POST`, `GET` and `DELETE /session`, below `/admin/api` like all calls. The answer has the name and the access. Sessions are in memory, as in US-02, at most 20 for each account, and the oldest goes first. The cookie is `__Secure-gonn-admin`, with the path `/admin/`, `Secure`, `HttpOnly`, `SameSite=Strict`. A request that says it is a refresh does not prolong the session.
- Logins go through the gate that peers and web readers use, as the service `admin`. A change of an account's password, access or state ends its sessions or applies to them at once.
- The app sends its build with each request. Another build gets `409` `reload`.
- `GET /site`: name, version, listeners, uptime. `GET /stats`: the JSON of `gonn stats`. Both are open to read-only accounts. `GET /journal`, the JSON of `gonn admin log`, is not.
- **The shared origin:** the report lists all that the listener serves and that comes from strangers, above all the attachments and sources of the reader API, and says for each why a browser does not run it. A gap is closed here.

Evidence: tests for each criterion of US-02, one of them over all registered calls; which also asks each with a read-only session; `web.admin` switched off during a request; an attachment with HTML and a script; a daemon test with a login over HTTPS.

<a id="t-04"></a>

### T-04: History of metrics

- `internal/metrichistory` takes snapshots of the counters and gives rows for a series, a time and a step. It follows [ADR 0004](adr/0004-a-short-history-of-metrics.md).
- Counters become rates between two samples, and a new start of the daemon begins again at zero. The p99 of a minute comes from the difference of two histograms, and is missing if nothing was observed. An hour has the mean of rates, the last value of gauges, and the highest p99.
- Free bytes of the storage directory become a metric, `gonn_storage_free_bytes`.
- The names of the series are those of Prometheus, with their labels.
- It runs only while the web port is on with `web.admin` or `web.peers`. A damaged file is set aside once and logged.

Evidence: tests with a clock of their own for a restart, a clock that jumps both ways, a peer that comes and goes, 1,000 series and the end of each period; the size after 90 days made in the test, and the time of a query over them, in the report.

<a id="t-05"></a>

### T-05: What needs attention

- One function takes the state of the site and the history, and returns the list of US-04: a stable name, how bad it is, the thing it is about, a sentence, and the page and chapter that help. Limits that `alerts.yml` has too are compared with it in a test.
- `GET /attention`, open to read-only accounts. An item that needs more past than there is (an hour without articles) waits until there is enough.
- It costs one snapshot at most every 5 seconds, however many browsers ask.
- The counts of what waits for review come from the present lists. An error in one of them is an item itself, not an empty list.

Evidence: a table test with each item just below and above its limit, and an idle new site that has none but what is true.

<a id="t-06"></a>

### T-06: The app's frame

- `web/admin`, in Preact and TypeScript, built to `dist/admin/v1` and tested like the newsreader. Colors and controls come from the newsreader's theme; what both need moves to a shared place, and the newsreader looks as before.
- Login, logout, the menu with what the account may see, the site's name, addresses for views, the way back after a login, the page for an old build, one way to show errors, and "not reachable since".
- A small set of parts for all later pages: table with a filter, form field with its error, and the dialog that asks before something is lost, which shows the daemon's own words.
- The logic is apart from the page and has its tests. Example answers in `internal/adminapi/examples` serve the tests of both sides.
- The content security policy stays as it is, so there are no inline styles.

Evidence: `make web-test`; a test that the built files have no address of another host; screenshots in light, dark and at the width of a phone.

<a id="t-07"></a>

### T-07: Overview page

- The page of US-04, with attention first, then site, articles and peers. It asks every 10 seconds, only while it is visible.
- New items are announced to a screen reader once, and do not take the focus.

Evidence: tests with a healthy site, one with each item, and one that stops answering; a look at a real site with a stopped peer.

<a id="t-08"></a>

### T-08: Metrics pages

- `GET /metrics/history?series=…&from=…&step=…`, open to read-only accounts, with at most 1,500 points for a series and 50 series.
- A chart part of our own in SVG, without a library and without Preact, since the peers' app has none and uses it too (T-12): lines and stacked areas, gaps, unit, legend, a pointer that keyboard and touch can move, a table view.
- Pages for feed, peers and one peer, storage, readers and searches, each with the four periods. The period is in the address. Each chart links to its metric in the reference.

Evidence: tests for scales, gaps, empty and single values; colors checked for contrast and color blindness in light and dark; the time to open with 90 days of data.

<a id="t-09"></a>

### T-09: Journal page

- The page of US-03, with filters for who, what and time, and further entries on demand. Filters are in the address.

Evidence: tests; a hostile name of a group and a reader that is shown as text.

<a id="t-10"></a>

### T-10: Handbook, load, security review

- All places that US-07 names. Every command shown was run, and the Apache example has lines that limit `/admin/` to some addresses, commented out.
- `AGENTS.md` says that the admin interface is private to its app ([ADR 0002](adr/0002-the-web-runs-the-actions-of-the-commands.md)).
- `make load` and `make relay-load` against the start of the epic, with `web.admin` on, the history running and a browser on the overview.
- The security review, against US-02 and ADR 0003, and the round through the browsers and with a screen reader.

Evidence: the docs tests; the numbers, the review and the round in reports.

<a id="t-11"></a>

### T-11: Welcome page in two parts

- `web/start` has a part for the interfaces and one for the documentation, each a `section` with a heading, and set apart by more than space. The interfaces are the more prominent ones. It has no scripts, as today.
- The part for the interfaces shows those that are on, and is left out if none is. The entry for `/admin/` comes with T-03.
- The handbooks use the same stylesheet, and look as before.

Evidence: tests of the page for each combination of switches; screenshots as in US-08 in the report.

<a id="t-12"></a>

### T-12: Statistics for peers

- `GET /peers/api/v1/{peer}/statistics?period=hour|day|week|quarter`, with the login and the refusals of the subscription call. A new call is additive, so the interface stays at `v1`. It is entered in `internal/apirecord/peers-v1.txt` and described in `management-api.md` and the client guide.
- The answer has two parts, `peer` and `site`, each with the present values and the series for the period. A number is in one of them only, so the app and other clients see whose it is. A direction without an agreement is `null`.
- **The series for the answer are named in the code, one by one.** Nothing is taken over because it is in the history, so a later metric does not get out by itself.
- Each request costs a password check. So one call brings all of a page, and the app asks when it is opened, when the period changes, and on a button, not by itself.
- The app gets a view for it beside the subscription, with the charts of T-08 and their table view. The page keeps working if the statistics cannot be read.
- The handbook for peers has the page that US-09 asks for, and the one on what does not work leads there.

Evidence: tests with two peers in which the name and the numbers of one are looked for in the answer to the other; a peer with one direction, a paused one and one without history; the record test; a daemon test with a delivered article that shows up.

## Notes

- **Chosen here:** 16 requests and 20 sessions, 1 hour and 12 hours, 10,000 journal entries.
- T-11 needs nothing of the rest, and can go to `main` at once.
- T-01 is useful by itself: the journal also shows what was done by command.
- T-06 is the largest ticket, because all later pages stand on it. It has no pages of its own but the login, so that it stays reviewable.
