# One NNTP listener pair: tickets

Derived from the [user stories](user-stories.md) and [ADR 0001](adr/0001-one-service-that-switches-modes.md). Approved by the operator on 2026-12-20, with T-06 and the migration of US-07.

```mermaid
flowchart TB
  T01["T-01: Sessions that switch modes"] --> T02["T-02: One listener pair in the site and the daemon"]
  T02 --> T03["T-03: Remove the fixed roles"]
  T02 --> T04["T-04: Conformance and the comparison with INN"]
  T02 --> T06["T-06: Versioned site.yaml and its migration"]
  T06 --> T05["T-05: Documentation"]

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Sessions that switch modes](#t-01) | US-02, US-03, US-04 | none | `3f69cdf0` |
| 🟢 [T-02: One listener pair in the site and the daemon](#t-02) | US-01, US-04 | [T-01](#t-01) | `9dafa0e7` |
| 🟢 [T-03: Remove the fixed roles](#t-03) | US-02, US-03 | [T-02](#t-02) | `395772fe` |
| 🟢 [T-04: Conformance and the comparison with INN](#t-04) | US-05 | [T-02](#t-02) | `de53a784` |
| 🟢 [T-06: Versioned site.yaml and its migration](#t-06) | US-07 | [T-02](#t-02) | `ce699d25` |
| 🟢 [T-05: Documentation](#t-05) | US-06 | [T-06](#t-06) | `e5e8196b` |

## Integration

- Branch `epic/one-nntp-listener`, started from `3bd120bf` (`main` with the approved stories and tickets, 2026-12-20).
- **Expand, migrate, contract.** T-01 adds the mode-switching service beside the transit and reader roles that the daemon still uses. T-02 moves the site, the daemon and the daemon tests to it in one step. T-03 then removes the old roles. That way every merged result passes `make check`.
- **T-02 is large because it can't be split safely.** Removing the old listener keys breaks every daemon test in `tests/` that sets `reader.implicit-tls`, about 30 files. Those tests can only pass together with the new keys and the new daemon wiring. Most of the changes are mechanical: a key renamed, plus `MODE READER` in one shared helper.
- **Shared code:** T-01 and T-03 both change `internal/nntp`, and T-02 depends on T-01's interface, so they run one after the other. After T-02, T-03 (`internal/nntp`), T-04 (`tests/conformance`, behind the `conformance` build tag) and T-06 (`internal/site`, `cmd/gonn`, `tests/`, chapters 05 and 16) touch separate files and can run in parallel. T-05 (prose in `docs/` and `README.md`) waits for T-06, since both change chapter 05 and T-05 has to describe the migration. The reference pages that tests read (`nntp-responses.md`, `cli.md`, the settings table in chapter 05) change with the code that those tests check, in T-01 and T-02, and not in T-05.
- Each ticket ends with a report in `reports/`, committed on its branch.
- All tickets merged and verified with `make check` on 2026-12-20. The [code review](code-review.md) found no missing requirement; one duplicated check was removed in `06d18c46`, and the other findings are kept with their reasons. The [demo](demo.md) ran at that revision. The comparison with INN awaits the operator (T-04).
- **Linux.** Linux runs happen in the Podman machine `podman-machine-default` (now 12 CPUs, 16 GiB). The operator allows it up to half this Mac, 64 GiB of memory, so the coordinator raises its memory before the first Linux run if the run needs more. After T-02 merges, and again at the end, `make check` runs there too, and so does `make image-test`, since T-02 changes the image's variables.

## Shared definition of done

- Code tickets are written test first (red, green, refactor). Behaviour is tested at the package's public interface: NNTP sessions over a socket in `internal/nntp`, the settings table and `site.yaml` in `internal/site`, the binary in `tests/`. Tests stay fast: no sleeps beyond what the existing harnesses use, and no new test longer than a second.
- `go vet` and the tests of the packages a ticket touches pass on its branch. `make check` passes on the integration branch after each merge.
- `TestTheCodeKeepsTheRecord` passes without any change to `internal/apirecord`. The epic changes no JSON interface.
- The ticket's report is committed and merged with its work.

<a id="t-01"></a>

### T-01: Sessions that switch modes

**Outcome.** `internal/nntp` can run one service that serves both modes: every session starts in transit mode, and `MODE READER` switches it to reader mode. The transit and reader roles stay as they are, and the daemon doesn't use the new service yet.

**Acceptance criteria.**

- A new option of `nntp.New` gives a mode-switching service, together with a way to turn reader mode on and off at a reload (the daemon's `reader.enabled` in T-02).
- Greeting `201 gonn ready`. In transit mode the session behaves as on the transit role today: the commands, `500` for reader commands, `AUTHINFO` against peer accounts, the idle timeout (US-02).
- `CAPABILITIES` follows the tables of US-02 and US-03: `MODE-READER` only while reader mode is on, before login, and not after a successful STARTTLS. On implicit TLS it is advertised. In reader mode `READER` is always advertised, `STARTTLS` too without TLS, and never `MODE-READER`, `IHAVE` or `STREAMING`.
- `MODE READER` answers as in the US-03 table, including the `502` with closing the connection after a peer login and while reader mode is off, and acceptance after a successful STARTTLS. A pending `AUTHINFO USER` is forgotten. A failed peer login doesn't prevent the switch.
- After the switch the session is a reader session as on the reader role today: `AUTHINFO` against reader accounts, `483` without TLS, `STARTTLS` keeps reader mode.
- Turning reader mode off ends the reader-mode sessions and keeps the transit sessions. When a listener closes, its reader-mode sessions end, as reader sessions do today, and its transit sessions keep running, as transit sessions do today.
- One session pool and one per-address login limit for both modes (US-04).
- `service=transit` or `service=reader` in the log lines, by mode, and `service=nntp` for connections refused before the greeting.
- `docs/reference/nntp-responses.md` lists the new answers: the greeting, `502 Already logged in as a peer`, and `MODE READER` in transit mode. `TestResponses…` in `internal/nntp/docs_test.go` passes.

**Tests (red first).** In `internal/nntp`, with the existing harness and a switching site:

- One test per row of the `MODE READER` table, plus `MODE READER` after STARTTLS, and `AUTHINFO USER`, `MODE READER`, `AUTHINFO PASS` answering `482`.
- A table test of `CAPABILITIES` over the states of both modes, on both transports, with reader mode on and off.
- A reader account's correct password before `MODE READER` gets `481`, and a peer's after it gets `481`.
- Turning reader mode off ends a reader-mode session and leaves a transit session open.
- A transit session and a reader-mode session take from the same pool: with a limit of 2 and one session of each, a third connection is refused. The same for the per-address login limit.
- The `service=` field of `login failed` before and after the switch, and of `connection refused`.
- A representative set of the existing transit and reader tests also runs against the switching service: login, `IHAVE`, streaming, `GROUP`, `ARTICLE` and `POST`. T-03 later moves all of them over.

<a id="t-02"></a>

### T-02: One listener pair in the site and the daemon

**Outcome.** A site has one NNTP listener pair, and the daemon serves peers and readers on it with the service from T-01.

**Acceptance criteria.**

- `internal/site`: new keys `nntp.enabled` (default on), `nntp.implicit-tls` (default `127.0.0.1:1563`) and `nntp.starttls` (default `127.0.0.1:1119`), with `GONN_NNTP_ENABLED`, `GONN_NNTP_IMPLICIT_TLS` and `GONN_NNTP_STARTTLS`. `transit.enabled`, `transit.implicit-tls`, `transit.starttls`, `reader.implicit-tls` and `reader.starttls` are removed, along with their variables.
- A `site.yaml` with a removed key is refused with a message naming its replacement, until T-06 migrates version 1 files. `gonn config set` and `gonn config get` with a removed key are refused the same way.
- `reader.enabled` describes and controls whether `MODE READER` switches. A reload that turns it off ends the reader-mode sessions.
- `concurrency.max-sessions` defaults to 256 and is described as concurrent NNTP sessions. `login.max-sessions-per-address` is described without "per service". The other session keys of US-04 keep their meaning and are shared by both modes.
- The daemon has one NNTP service. The reload binds, moves and closes its two listeners as it does today.
- `gonn status` prints `NNTP implicit TLS` and `NNTP STARTTLS`, and its JSON has `nntp_implicit_tls` and `nntp_starttls` instead of the four old fields.
- `tests/`: the daemon tests use the new keys. Reader connections go through one helper that sends `MODE READER` before logging in. `tests/image_test.go` sets the new variables.
- The pages that tests read change with the code: `docs/reference/cli.md`, and the settings table in `docs/handbook/05-configuration.md`.

**Tests (red first).**

- `internal/site`: the defaults, variables and descriptions of the new keys. A `site.yaml` with each removed key is refused, and the message names the new key.
- `cmd/gonn`: `gonn config set transit.starttls …` is refused with the new key in the message. `clidoc_test` passes.
- `tests/`: a site with default settings shows two NNTP addresses in `gonn status`, text and JSON. A peer feeds and a reader reads on the same implicit-TLS port, and on the same STARTTLS port. A reload moves one listener and empties the other. A reload that turns `reader.enabled` off ends a reader's session and keeps a peer's.
- The existing daemon tests pass after the migration.

<a id="t-03"></a>

### T-03: Remove the fixed roles

**Outcome.** `internal/nntp` has only the mode-switching service. `TransitRole`, `ReaderRole` and the option that chose between them are gone.

**Acceptance criteria.**

- `nntp.Options` has no role. Every branch on the service's role is either removed or turned into a branch on the session's mode.
- The read buffer: a session keeps the one it starts with, transit's larger buffer, after `MODE READER`. Changing it while bytes may already be buffered isn't worth the risk. The report gives the memory this costs per reader session.
- The `internal/nntp` test harness has no role either. Its reader helper sends `MODE READER`, and every existing transit and reader test runs against the one service.
- `grep -rn 'TransitRole\|ReaderRole' --include=*.go .` finds nothing.

**Tests.** No new behaviour. Every existing test in `internal/nntp` passes after the move to the one service, and `make check` passes. The report lists any test that had to change its expectation, and why.

<a id="t-04"></a>

### T-04: Conformance and the comparison with INN

**Outcome.** The conformance suite runs against gonn's single listener pair, and a fresh comparison with INN is saved in the epic.

**Acceptance criteria.**

- `tests/conformance/setup.go` and `inn-setup.md` (in the conformance directory) give gonn one listener pair, reachable from the harness and from INN. `GonnReader` sends `MODE READER` before logging in.
- New checks in the suite, run against both servers where they apply: `CAPABILITIES` before and after `MODE READER`, `MODE READER` before and after STARTTLS, and `MODE READER` after a peer login.
- A full run with `GONN_CONFORMANCE_DIR`, saved as `reports/inn-comparison.md`, with every difference between gonn and INN explained in `reports/T-04.md`.

**Verification.** `go vet -tags conformance ./tests/conformance/...` and the suite's unit tests without `GONN_CONFORMANCE_DIR`. The full run needs the test setup with INN. If the coordinator can't reach it, the ticket is done when the suite has been changed and checked as far as that goes, and the run is marked as awaiting the operator.

<a id="t-05"></a>

### T-05: Documentation

**Outcome.** Every document describes one listener pair, and readers are told about `MODE READER`.

**Acceptance criteria.**

- The operator's handbook, chapters 02, 03, 05 (prose), 08, 10, 15 and 18: one pair of ports for peers and readers, the modes, `reader.enabled`, the shared session settings, and no advice to give readers another address or port.
- `docs/examples/quadlet/gonn.container` publishes two NNTP ports. The firewall redirect in chapter 18 covers 563 and 119 only.
- The peer and reader handbooks, the handouts (`docs/handouts/`), and the reader handouts in the web apps, wherever they name the ports. The reader handbook says that the newsreader must send `MODE READER`, and what a reader sees if it doesn't (`481`).
- `README.md`, and the INN peer handout's stunnel setup.

**Verification.** No test is added.

- `grep -rnE 'transit\.(enabled|implicit-tls|starttls)|reader\.(implicit-tls|starttls)|GONN_(TRANSIT|READER)_(IMPLICIT_TLS|STARTTLS|ENABLED)|1564|1118' docs README.md` finds nothing.
- `make check` passes, documentation tests included.
- Chapter 10 and the reader handout are read once from start to finish, and the report names anything left unclear.

<a id="t-06"></a>

### T-06: Versioned site.yaml and its migration

**Outcome.** `site.yaml` has a format version. gonn migrates a version 1 file to version 2 on start, and refuses the removed variables.

**Acceptance criteria.**

- `internal/site` reads the top-level `version`. Missing means 1. 2 is current, and anything else is refused with a message naming it. `gonn init` and every save write `version: 2`.
- The migration is a list of steps, one per version. The step from 1 to 2 follows the table in US-07, works on the YAML document so the operator's comments and order stay as they are, and reports each change.
- `gonn serve` and `gonn config set` migrate and write the file atomically (`sitefile`), keep the original as `site.yaml.v1` unless one already exists, and log each change. Commands that only read migrate in memory and write nothing.
- `gonn serve` refuses to start while one of the five removed variables is set, and names the replacement.
- Chapter 16: the version, what happens on start, `site.yaml.v1`, going back, and a note for this upgrade. Chapter 05 and `cli.md`: the `version` key, as far as their tests read them.

**Tests (red first).**

- `internal/site`: table tests over the US-07 rows: one address set, both set and equal, both set and different (the reader's wins), `transit.enabled` off with readers on, `concurrency.max-sessions` set and unset. Comments survive. Missing, 1, 2 and 3 as the version. An existing `site.yaml.v1` is kept.
- `cmd/gonn`: `gonn config get` on a version 1 file shows the migrated values and leaves the file alone. `gonn config set` writes version 2 and `site.yaml.v1`.
- `tests/`: a daemon starts on a version 1 file with four listener keys and comes up on the expected two ports, and the site holds the version 2 file and `site.yaml.v1`. With `GONN_READER_IMPLICIT_TLS` set, the start fails with the message naming `GONN_NNTP_IMPLICIT_TLS`.

## Notes

- After the merge of T-01, one `make check` failed in a daemon package, and the output that would name the test was lost. Five runs after it passed. Later runs keep their logs, so a repeat can be traced. During T-02 a full run failed `TestNewArticlesGoBeforeABacklog/4/streaming` in `internal/outbound`, a package this epic doesn't touch. It passed alone 5 times and in every later run, so it looks load-dependent. It is probably the same flake.
- **Linux run at the T-02 merge (`7de8b29c`):** `make check` passes in a `golang:1.27` container in the Podman machine, run as uid 1000. As root, `TestReloadWithADamagedSiteOrPeerFileKeepsTheOldConfiguration` fails, because root can read a file whose mode is 000. That's the run's setup, not a fault in gonn; CI doesn't run as root.

- **T-04's full run with INN awaits the operator.** The lab wasn't reachable (INN at 192.168.1.10 didn't answer, and `~/gonn-conformance` was empty). The suite was changed and checked without it, and gonn's side of the new checks was run against a local daemon. [reports/T-04.md](reports/T-04.md) has the steps and the command for the run.
