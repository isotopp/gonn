```mermaid
flowchart TB
  T01["T-01: A legacy peer"]
  T02["T-02: Who has this address"]
  T03["T-03: Incoming legacy feed"]
  T04["T-04: Outgoing legacy feed"]
  T05["T-05: Numbers, warnings and a real INN"]
  T06["T-06: Documentation"]
  T01 --> T02
  T02 --> T03
  T01 --> T04
  T03 --> T05
  T04 --> T05
  T05 --> T06

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04 done
  class T05 inflight
  class T06 todo
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: A legacy peer](#t-01) | US-01 | none | `9fd87282` |
| 🟢 [T-02: Who has this address](#t-02) | US-03 | [T-01](#t-01) | `337a0851` |
| 🟢 [T-03: Incoming legacy feed](#t-03) | US-02 | [T-02](#t-02) | `d2d603ae` |
| 🟢 [T-04: Outgoing legacy feed](#t-04) | US-04 | [T-01](#t-01) | `714d8684` |
| 🔶 [T-05: Numbers, warnings and a real INN](#t-05) | US-01, US-02, US-04 | [T-03](#t-03), [T-04](#t-04) | |
| 🟥 [T-06: Documentation](#t-06) | US-05 | [T-05](#t-05) | |

Status: approved by the operator on 2026-12-29. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- Branch `epic/legacy-feeds`, started from `bb3005b7`. One worktree and branch for each ticket, merged with `--no-ff`.
- Code is written test first. A ticket is done when its criteria hold, its tests pass and `make check` passes on the merged result. Tests are package tests where possible, and fast.
- Each ticket leaves a report in `reports/`, committed on its branch.

<a id="t-01"></a>

### T-01: A legacy peer

- The peers file has a `legacy` entry for a peer: from where it connects (names, addresses, networks), and, if gonn feeds it, host, port, connections and queue window. A new entry beside the old ones, so files without it load as before.
- Commands set and remove both directions. They refuse what US-01 names: networks that are too wide, loopback and unspecified addresses, overlaps between peers, and a peer with an NNTP login. In the same way, the commands that set a login refuse a legacy peer. The peers file is checked by the same rules when it is loaded.
- Web accounts of the peer, pause, removal, limits and `Path` identities work as before.
- `peer list` and `peer status` show `legacy` and the addresses, in text and JSON.

Evidence: registry and command tests, one for each refusal.

<a id="t-02"></a>

### T-02: Who has this address

A package that says which legacy peer an address belongs to, or none.

- It looks up names at start, on `reload` and every 15 minutes, all IPv4 and IPv6 addresses, in the background and with a time limit. A question from a session never waits for the DNS.
- After a failed lookup the last answer holds for a day. An address that two peers share through names belongs to neither. Loopback answers are ignored. An IPv4 address in IPv6 form is the same address.
- Changes, failures and shared addresses are logged once each.

Evidence: package tests with a stand-in resolver and clock.

<a id="t-03"></a>

### T-03: Incoming legacy feed

- A session on the STARTTLS port asks T-02 once, when it connects. From a legacy peer it may send articles at once, and the log and the counters have the peer's name.
- `STARTTLS` and `MODE READER` end that for the session. What follows needs TLS and a login, and with them reading, posting and feeding from that address work as from any other.
- `AUTHINFO` without TLS is refused. `CAPABILITIES` offers what the session may do. Such a session counts against the peer's limits, and not among those that have not logged in.
- Removing or changing the peer ends its sessions, as with a changed login.

Evidence: session tests for each rule, each also from a foreign address and on the port for implicit TLS; a test that no command for readers works before TLS and login.

<a id="t-04"></a>

### T-04: Outgoing legacy feed

- gonn connects without TLS, reads the greeting and sends, with streaming where the other side has it. It gives neither a name nor a password.
- On `480` or `483` it logs that the peer wants a login or TLS, which a legacy feed cannot give, and tries again later, as after other refusals.
- The code cannot send a password on a connection without TLS, whatever the peers file says.

Evidence: tests with a stand-in peer, which records every byte that gonn sends.

<a id="t-05"></a>

### T-05: Numbers, warnings and a real INN

- `gonn stats`, the metrics and a warning at start mark legacy peers.
- A feed in each direction with the INN of the conformance tests, configured with nothing but `incoming.conf`, `newsfeeds` and `innfeed.conf`. The files are kept for the docs.
- `make load` and `make relay-load` against the baseline.

Evidence: the metrics table test; the transcript of both feeds in the report.

<a id="t-06"></a>

### T-06: Documentation

All places US-05 names. The recipes use the INN files of T-05 and say first what a legacy feed gives up.

Evidence: the docs tests; every command shown was run.

## Notes

- **Not before signed control messages is in `main`** (operator, 2026-12-29). The branch then takes in `main` first, and the plan is checked against the changed code. The start commit above stays the base for the review.
- **In parallel:** T-02 and T-04 can run beside each other after T-01.
- T-05 needs the operator's INN test host. If it cannot be reached, a real INN in a container takes its place, and the report says so.
