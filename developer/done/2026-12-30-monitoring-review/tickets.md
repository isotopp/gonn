```mermaid
flowchart TB
  T01["T-01: Rules for faults that lose articles"]
  T02["T-02: Margin for free space, expiry, history"]
  T03["T-03: Why a peer gets nothing"]
  T04["T-04: Connections and open files"]
  T05["T-05: Numbers for logins"]
  T06["T-06: Journal with kinds and limits"]
  T07["T-07: Logins in the journal"]
  T08["T-08: Peers' changes, and what gonn does itself"]
  T09["T-09: Old and new values"]
  T10["T-10: Who used a command"]
  T11["T-11: Handbook"]
  T12["T-12: Disk, certificate and process"]
  T13["T-13: Services without numbers"]
  T01 --> T02
  T01 --> T03
  T01 --> T04
  T04 --> T05
  T06 --> T07
  T05 --> T07
  T06 --> T08
  T06 --> T09
  T06 --> T10
  T02 --> T11
  T03 --> T11
  T07 --> T11
  T08 --> T11
  T09 --> T11
  T10 --> T11
  T04 --> T12
  T05 --> T13
  T12 --> T11
  T13 --> T11

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07,T08,T09,T10,T11,T12,T13 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Rules for faults that lose articles](#t-01) | US-01 | none | `918a68c6` |
| 🟢 [T-02: Margin for free space, expiry, history](#t-02) | US-01, US-06 | [T-01](#t-01) | `586db547` |
| 🟢 [T-03: Why a peer gets nothing](#t-03) | US-02 | [T-01](#t-01) | `586db547` |
| 🟢 [T-04: Connections and open files](#t-04) | US-03 | [T-01](#t-01) | `586db547` |
| 🟢 [T-05: Numbers for logins](#t-05) | US-04 | [T-04](#t-04) | `586db547` |
| 🟢 [T-06: Journal with kinds and limits](#t-06) | US-01, US-05 | none | `acf34296` |
| 🟢 [T-07: Logins in the journal](#t-07) | US-05 | [T-05](#t-05), [T-06](#t-06) | `acf34296` |
| 🟢 [T-08: Peers' changes, and what gonn does itself](#t-08) | US-05 | [T-06](#t-06) | `acf34296` |
| 🟢 [T-09: Old and new values](#t-09) | US-05 | [T-06](#t-06) | `acf34296` |
| 🟢 [T-10: Who used a command](#t-10) | US-05 | [T-06](#t-06) | `acf34296` |
| 🟢 [T-11: Handbook](#t-11) | US-06 | [T-02](#t-02), [T-03](#t-03), [T-07](#t-07), [T-08](#t-08), [T-09](#t-09), [T-10](#t-10), [T-12](#t-12), [T-13](#t-13) | `5d94502a` |
| 🟢 [T-12: Disk, certificate and process](#t-12) | US-07 | [T-04](#t-04) | `586db547` |
| 🟢 [T-13: Services without numbers](#t-13) | US-07 | [T-05](#t-05) | `586db547` |

Status: approved in advance by the operator on 2026-12-30. The operator approved the work on 2026-12-30, with T-12 and T-13 for the smaller findings that were left for later. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- The epic starts when the refactoring epic is merged and checked, from a branch `work/monitoring` cut from `work/refactoring`. It does not wait for `main`. Starting commit: `e8eeda11`, before the refactoring was complete; the rest of it is merged in as it comes. **T-01 depends on nothing** and runs beside the first refactoring tickets.
- T-04, T-05 and T-07 need the security epic, which changes the limits that they count.
- **Side by side:** T-01 beside T-06; then T-03 beside T-04 and one of T-08 to T-10. **One after the other:** T-02 to T-05, T-12 and T-13 all add numbers to `internal/counters` and `internal/management`; T-08, T-09 and T-10 all change `cmd/gonn/journal.go`.
- Each new number has its line in `docs/reference/metrics.md`, which tests compare. Each new rule has its item in `internal/attention` and a test in `alerts_test.yml`. Label values come from fixed lists.
- None of these is on the path of every article. If one turns out to be, `make load` and `make relay-load` are run.
- A ticket is done when its criteria hold and `make check` passes on the merged result, with `make web-test` if `web/` changed.
- The epic ends with the code review, `demo.md` and `CHANGELOG.md`.

<a id="t-01"></a>

### T-01: Rules for faults that lose articles

- `GonnStoreFailed`: `gonn_store_failed` for `cycbuff:.*` (page) and `queue:.*` (ticket).
- `GonnSyncStalled`: no round has ended for five minutes (page). Silent just after a start.
- `GonnAdmissionStopped` as an average over ten minutes with `for: 5m`, so that a state that comes and goes counts and an outage of two minutes does not.
- `GonnSlowSync` also looks at the databases.
- An item on the first page for each. A line `sync takes long` with the store after 10 s, once for each time it hangs.

Evidence: the fault hooks `write cycbuff:default EIO` and a held sync, seen in `/admin/api/attention`; promtool for the four shapes in the report.

<a id="t-02"></a>

### T-02: Margin for free space, expiry, history

- gonn takes articles again at the limit plus 5 % or 100 MiB, whichever is more. The reference says so.
- `gonn_expiry_runs_total{result}` and a rule for a failed run in the last 25 hours.
- `decision="spam"` in the history, and on the chart.

Evidence: free space that goes up and down by a byte changes the state once.

<a id="t-03"></a>

### T-03: Why a peer gets nothing

- Warning, information and last error as in US-02. `gonn_outbound_failures_total{peer,step}` with `connect`, `login`, `negotiate`, `session`, `timeout`.
- `gonn_outbound_dropped_total{peer,reason}` with `expired`, `overwritten`, `malformed`, `withdrawn`, and a rule for the first three.
- The field in the JSON of `gonn peer status` is new and may be missing.

Evidence: the four hostile peers of the report as tests, with fake time where possible.

<a id="t-04"></a>

### T-04: Connections and open files

- `gonn_nntp_sessions{state}`, `gonn_nntp_sessions_limit`, `gonn_nntp_connections_refused_total{reason}`, and the same for the limits on web connections that the security epic made.
- A failed accept: a warning once until it works again, counted.
- `process_open_fds` and `process_max_fds`, absent where the system does not tell.
- Rules for sessions above 90 % of the limit for ten minutes, and for any failed accept.

Evidence: a daemon with 12 sessions; the accept with a listener that fails.

<a id="t-05"></a>

### T-05: Numbers for logins

- `gonn_logins_total{service,result}`, `gonn_login_addresses_locked`, and two rules. A login that finds no free place is also in the log.

Evidence: one test for each service and result.

<a id="t-06"></a>

### T-06: Journal with kinds and limits

- Columns for kind, service, address, old, new, count and until; present rows become `change`. Limits for each kind; the daily expiry deletes by age.
- `gonn admin log --kind`, and a choice on the page.
- An entry that fails for good goes to `ControlWrite` (M-10).

Evidence: a store from v0.10.0 opens and shows the same; a full kind leaves the others alone; `EIO` on `metadata.sqlite` during a command sets the state.

<a id="t-07"></a>

### T-07: Logins in the journal

- Logins and logouts of admins and readers, sessions ended by an operator, first use in a day by peers.
- Failed logins collected in memory, written once a minute, by service, address (IPv6 by /64) and hour, at most 20 addresses.
- Written after the reply. Addresses of readers go after 30 days, and with the account.

Evidence: with fake time, 10,000 failures from 1,000 addresses in an hour give at most 21 rows for each service.

<a id="t-08"></a>

### T-08: Peers' changes, and what gonn does itself

- A peer's change of its subscription, old and new, also in the log. Control messages that took effect, keys that a refresh changed, buffers that gonn removed, an expiry that failed, each by `gonn`.

<a id="t-09"></a>

### T-09: Old and new values

- For settings, access, limits, addresses, patterns and rules. For long lists what was added and removed, at most 500 characters. For a secret `changed`.
- `TestNoActionEntersAPassword` covers both values.

<a id="t-10"></a>

### T-10: Who used a command

- `SUDO_USER`, else the user of the caller if it is not that of the daemon, else `command`. Shown as said by the command. `--by command` still finds all of them.

<a id="t-11"></a>

### T-11: Handbook

- Chapters 11, 15 and 20, the references for metrics and log messages. What to do for each new alert is in chapter 17.
- This ticket needs no tests beyond those that compare the references with the code.

<a id="t-12"></a>

### T-12: Disk, certificate and process

- `gonn_certificate_expiry_timestamp_seconds` and `gonn_storage_min_free_bytes`, and a rule for each. The rules that need other exporters stay.
- `go_goroutines`, `process_resident_memory_bytes` and `process_cpu_seconds_total`, absent where the system does not tell. No library is added.

Evidence: a certificate that is renewed changes the number at the reload; promtool for both rules, without other exporters.

<a id="t-13"></a>

### T-13: Services without numbers

- Reading over NNTP: `gonn_reader_commands_total` and a duration by group of commands. The groups are a fixed list.
- Requests to the admin interface and to the peers' app and API, by app and result.
- `XPAT` refused for want of a place, transfers that the sender broke off, outbound `Aborted`, control messages that wait, and the duration of mail to moderators.
- A rule for `gonn_search_damaged_blocks`.

Evidence: a test for each number; `make reader-load` before and after.
