# gonn documentation

This directory will hold the user-facing documentation for gonn. Its centrepiece is the **gonn operators handbook**: how to set up, run, connect, and look after a gonn site. Next to it sit **handouts**, short documents an operator gives to other people (peer administrators, reader users and moderators), and a **reference** section.

This file is the plan. It fixes the layout, says what each page must cover, and records the order in which to write them. Update the status table when a page lands.

Documentation for people working *on* gonn stays in `developer/`. The top-level `README.md` stays as the quick start and points here.

## Audiences

| Reader | Needs | Where |
|---|---|---|
| Site operator | Install, configure, connect, maintain, and monitor a site | `handbook/` |
| Peer administrator at another site | What we need from them, what we give them, how to change their feed | `handouts/peers/` |
| Reader (end user) | How to connect a newsreader, read, post, and cancel | `handouts/readers/` |
| Moderator of a moderated group | How to read the mails gonn sends and post approved articles | `handouts/moderators/` |
| Anyone looking up a detail | Every command, setting, file, variable, and metric | `reference/` |

The handbook explains *why* and *in what order*. The reference lists *everything*, without narrative. Handbook chapters link to reference entries instead of repeating tables.

## Layout

```text
docs/
├── README.md                     this plan
├── handbook/
│   ├── README.md                 table of contents and how to read the handbook
│   ├── 01-concepts.md
│   ├── 02-planning.md
│   ├── 03-installing.md
│   ├── 04-tls.md
│   ├── 05-configuration.md
│   ├── 06-storage.md
│   ├── 07-groups.md
│   ├── 08-peers.md
│   ├── 09-subscriptions.md
│   ├── 10-readers.md
│   ├── 11-monitoring.md
│   ├── 12-maintenance.md
│   ├── 13-backup-and-recovery.md
│   ├── 14-performance.md
│   ├── 15-security.md
│   ├── 16-upgrading.md
│   └── 17-troubleshooting.md
├── handouts/
│   ├── peers/
│   │   ├── peering-request.md    what to send a prospective peer, and what to ask for
│   │   ├── feed-subscription.md  how a downstream peer views and changes its feed
│   │   └── depeering.md          how either side ends an agreement
│   ├── moderators/
│   │   └── approving.md          reading a submission, posting the approved article
│   └── readers/
│       ├── getting-started.md    account, server, ports, TLS, newsreader setup
│       ├── posting.md            posting rules, crossposts, moderated groups, post limits
│       └── cancel-and-supersede.md
├── reference/
│   ├── cli.md                    every gonn command and flag
│   ├── site-yaml.md              every site.yaml setting, with config keys
│   ├── storage-yaml.md
│   ├── peer-files.md             identity.yaml, allowed.yaml, requested.yaml, effective.yaml, outbound.sqlite
│   ├── environment.md            GONN_* variables
│   ├── metrics.md                gonn stats lines and gonn_* Prometheus series
│   ├── management-api.md         HTTPS endpoints, auth, ETags, status codes
│   ├── site-directory.md         what lives where in a site directory, owners and modes
│   ├── nntp-responses.md         which NNTP codes gonn sends and when
│   └── glossary.md               operator-facing glossary
└── examples/
    ├── systemd/gonn.service
    ├── systemd/gonn-report.service and .timer
    ├── prometheus/scrape.yml
    ├── prometheus/alerts.yml
    ├── prometheus/alerts_test.yml
    ├── prometheus/blackbox.yml
    ├── tls/gonn-md-message        Apache mod_md hook
    └── tls/certbot-deploy-hook    certbot deploy hook
```

Numbered chapter files keep the reading order visible in a directory listing. Links between pages use relative paths so they work on GitHub and in a checkout.

## The operators handbook

Each chapter below lists what it must cover. Commands and facts named here already exist in gonn unless marked **(gap)**. A gap is something an operator will ask about that gonn does not yet provide; the chapter says so plainly and describes the workaround, and the gap goes into the list at the end of this file.

### 01 Concepts

The mental model an operator needs before touching anything. Short, with one diagram.

- What gonn is: a single-binary transit and reader server in the INN tradition.
- The three services: transit (peers), reader (NNRP), management (HTTPS API, web app, metrics). The control socket for local administration.
- How an article flows: offer, admission, filing to a buffer, history and overview, queueing per outbound peer, delivery.
- Feed agreements are per direction: inbound and outbound are configured separately.
- Requested subscription, admin limits, effective subscription.
- History versus body availability: why an article can be known but gone.
- The site directory as the unit of administration; the daemon user.
- Link to `reference/glossary.md`, derived from `developer/done/2026-11-29-gonn/GLOSSARY.md`.

### 02 Planning a site

Decisions to make before installing, as a checklist.

- Role of the site: leaf, hub, transit-only, reader-only, or mixed.
- Path identity: choose the fully qualified Netnews name once. It appears in `Path`, generated Message-IDs, and peer names.
- Hostnames, DNS, reverse DNS (it appears in `Injection-Info`).
- Which listeners face the network and which stay on loopback; port plan (563/119 conventions versus gonn's loopback defaults 1563/1119/1564/1118).
- Hardware sizing: disk for buffers, SSD versus spinning disk, RAM, CPU. Rough numbers from `developer/improvement-plan.md` measurements.
- Retention targets and how they translate into buffer sizes (see 06).
- Group selection: which hierarchies to carry.
- Who the first peers are and whether you can get a full feed.
- Abuse contact (`mail-complaints-to`) and policy pages.

### 03 Installing a server

From nothing to a running daemon under a service manager.

- Building: `go build -mod=vendor -o gonn ./cmd/gonn`, `CGO_ENABLED=0` for a static binary, cross-compiling for Linux. Install location (`/usr/local/bin/gonn`).
- Creating the daemon user and group, and the site directory (`/var/lib/gonn`, mode `0700`).
- `gonn init --site`, with and without `--tls-cert`/`--tls-key`. What `init` creates.
- Running in the foreground with `gonn serve`, stopping with SIGTERM or SIGINT.
- Running under systemd: a unit file in `examples/systemd/`, hardening options, environment variables, restart policy, logging to the journal. gonn has no daemon mode of its own, which is the right fit for systemd.
- Running in a container: volume for the site directory, `GONN_THREADS` and CPU limits.
- Running administrative commands as the daemon user (`runuser -u gonn -- gonn ...`), and the control socket's ownership rules.
- First checks: `gonn stats`, `gonn config show`.
- Opening listeners to the network: `config set transit.implicit-tls`, `transit.starttls`, firewall rules.

### 04 TLS certificates

- Self-signed certificate from `init` and when it is acceptable (testing, peers that pin a CA file).
- Using a public certificate. The ACME paths: Apache `mod_md` (move the hook script from the top-level README into `examples/tls/`), certbot deploy hook, other ACME clients.
- Key and certificate file permissions for the daemon user.
- Rotation: replace files, `gonn reload`; the 12-hour automatic check; what happens with a bad replacement.
- One certificate serves transit, reader, and management.
- Outbound TLS is covered in 08.

### 05 Configuration

How configuration works, not a list of keys (that is `reference/site-yaml.md`).

- Three sources: `site.yaml` (site settings), `storage.yaml` (buffers and rules), per-peer files under the peers path. Plus `readers.yaml`.
- Changing settings on a running site with `gonn config set` and `show`.
- Hand edits and `gonn reload`; a failed reload keeps the running settings.
- What needs a restart: `paths`, and `GONN_*` environment variables.
- Article policy settings: `articles.max-bytes`, `history-window`, `crosspost-limit`, `owner-withdrawal-window`, `expire-at`.
- Site identity: `path-identity`, `mail-complaints-to`.
- Keeping configuration under version control: which files are safe to commit and which hold secrets.

### 06 Setting up storage

- How buffers and metabufs work: fixed-size preallocated members written in turn as one ring, retention as a function of total size and feed volume.
- Sizing buffers: measure daily volume from `gonn_accepted_bytes_total`, multiply by the retention target, add headroom. A worked example.
- Filesystem choice and placement; one disk or several; preallocation behaviour on Linux and macOS.
- Storage rules: first match wins, the final rule must match everything, the whole crosspost goes to one place. Separating binaries, local groups, and the rest.
- `trash` as a destination.
- Staging and applying: `storage metabuf add`, `storage buffer add [--metabuf]`, `storage rule set`, `storage sync`, `storage rule list`, `storage buffer list [name]`.
- Growing a metabuf by adding a member at the write point.
- Retiring a member, the ring horizon, `drain`, and removal (`remove`, `remove --automatic`, `cleanup`); moving groups to another metabuf and removing an empty one.
- The storage section of `gonn stats`.
- Durability: the sync round, what a process crash and an OS crash or power loss can lose, synced reader posts, `GONN_SYNC_INTERVAL`, `GONN_SYNC_BYTES`, `GONN_SPOOL_RESERVE`, and the trade-offs.
- Full and failing disks: `GONN_MIN_FREE`, the admission states and what to do in each, preallocation on ZFS and Btrfs, and quotas.
- The metadata database (`storage/metadata.sqlite`): what it holds, how it grows, where to put it.

### 07 Newsgroups and control messages

- The carried-group catalogue: `group add`, `list`, `moderate`, `remove`.
- Group pattern syntax (exact, `hier.*`, `*`, `!`), precedence and ties. Used by groups, storage rules, subscriptions, and reader accounts, so this chapter is the canonical explanation and others link here.
- Bootstrapping a catalogue from an upstream's active list. **(gap: no import command; document a scripted approach.)**
- Reviewing `newgroup` and `rmgroup`: `group control list`, `approve`, `ignore`. How often to review (see 12).
- Pending controls in `metadata.sqlite`, `GONN_MAX_PENDING_CONTROLS`, and the `checkgroups` script workflow (`group control checkgroups`, `group apply`) with an example.
- Moderated groups: the way of a post to the moderator and back, wrapped and plain mail and how to choose, articles from peers without `Approved`, descriptions. The setup is in 10.
- Local hierarchies (`local.*`) and keeping them from leaking to peers.

### 08 Adding peers

The longest chapter. A peer relationship has two directions, and each needs work on both sides.

- Before you start: agree on Path identities, addresses, TLS mode, group sets, and volume. Name the peer after its Path identity, in lowercase, so loop avoidance works.
- **Inbound (they feed us):** `gonn peer inbound set <peer> <login>`, password prompt or `--password-file`. What to send them: our host, port, TLS mode, login, and how to pass the password safely. Opening the transit listener. What they must configure on their side, with examples for INN (`innfeed.conf`, `newsfeeds`) and another gonn.
- **Outbound (we feed them):** `gonn peer outbound set <peer> <host:port> <login>`, `--tls-mode`, `--tls-name`, `--tls-ca`. Setting `path-identity`. Setting admin limits before the feed starts. What we need from them: address, TLS mode, CA if private, credentials, the groups they want.
- **Both directions:** the order of operations so neither side drops articles during setup; a test checklist using `gonn peer status`, `gonn stats`, and a test article in a test group.
- Streaming versus `IHAVE`, `GONN_OUTBOUND_WINDOW`, idle connection behaviour.
- Rotating peer credentials: run `set` again.
- Pausing, resuming, and purging: `peer pause|resume <peer> [inbound|outbound|all]`, `peer purge`.
- Queue window per peer (`outbound.queue-window` in `identity.yaml`).
- Removing a peer: `peer inbound remove`, `peer outbound remove`, what happens to its queue and directory. Pair with `handouts/peers/depeering.md`.
- Interoperating with INN: lessons from `developer/done/2026-11-29-gonn/inn-relay/` (TLS tunnel on the INN side, password auth).

### 09 Subscriptions and unsubscriptions

"Subscription" means two different things for an operator, and the chapter must keep them apart.

**What we send to a downstream peer.**

- Admin limits (`peer subscription limit`) versus the peer's own request (`peer subscription request`), the effective intersection, and `peer subscription show`.
- Letting the peer manage its own request: enabling the management listener (`management.address`, `management.enabled`), giving it dedicated logins with `gonn peer user add|list|rotate|remove`, and sending it `handouts/peers/feed-subscription.md`.
- Changes apply to new arrivals only; queued work keeps its old selection. How to clean up after narrowing (`peer purge`).
- Unsubscribing a peer from a hierarchy: narrow the limit, or have the peer narrow its request. Stopping the feed entirely: pause, then remove the outbound agreement.
- Hand edits of `allowed.yaml` and `requested.yaml`, then `gonn reload`.

**What an upstream peer sends to us.**

- gonn accepts offers only for carried groups, so the catalogue is the first filter. Removing a group from the catalogue stops accepting it.
- Asking an upstream to change our feed: what to request, with an email template in `handouts/peers/`. If the upstream runs gonn, use its web app or API with the login it gave us.
- Refused and deferred offers as a signal that the upstream sends more than we carry (`gonn stats` counters).

### 10 Reader accounts

- Enabling the reader service: `reader.enabled`, `reader.implicit-tls`, `reader.starttls`, exposing it to the network.
- Adding users: `gonn reader add <name> --groups ...`, password prompt or `--password-file`. Generating and delivering initial passwords.
- Group access: `reader groups`, pattern syntax (link to 07), empty policy means no groups.
- `reader list`, `reader disable`, `reader enable`, `reader rotate`, `reader remove`, and what removal does to post ownership.
- Posting policy: carried and allowed destinations; `articles.crosspost-limit`; post limits per account.
- Setting up moderated groups, as one sequence from the mail account to the first approved article: the password file, the `mail` keys, `gonn mail check`, `gonn moderators`, accounts that moderate.
- Injection headers, `Injection-Info`, reverse DNS, `mail-complaints-to`.
- Cancel and supersede by owners; the ownership window.
- Bulk provisioning by script. **(gap: no bulk import; document a loop over `--password-file -`.)**
- What to send to a new user: `handouts/readers/getting-started.md` filled in with site details.
- Handling abuse: disabling an account, cancelling its posts. **(gap: no operator cancel command; describe what is possible today.)**

### 11 Monitoring

- `gonn stats`: what each line means and which ones to watch.
- Prometheus: the plain listener (`metrics.address`, `metrics.enabled`) and the authenticated `/metrics` on the management listener (`metrics.token-file`). Scrape configs in `examples/prometheus/scrape.yml`.
- Metric reference lives in `reference/metrics.md`; the chapter explains the useful derived signals:
  - feed health: rate of `gonn_articles_total` by outcome; accepted versus refused and deferred;
  - writer saturation: `rate(gonn_filing_busy_seconds_total)` approaching 1;
  - disk flush cost: `gonn_spool_sync_seconds_total` per sync;
  - outbound backlog: `gonn_outbound_waiting` per peer, and reply outcomes per peer;
  - posts that could not be mailed to a moderator, and posts over a limit;
  - restarts: `gonn_start_time_seconds`.
- Suggested alerts with thresholds in `examples/prometheus/alerts.yml`: feed stopped, backlog growing, peer refusing everything, writer saturated, certificate close to expiry (via a blackbox probe), daemon down.
- Logs: gonn logs with `slog` to standard error; what the startup settings line shows; what to grep for. **(gap: no log level or format setting.)**
- Dashboards: a suggested Grafana layout. **(gap: no shipped dashboard.)**
- External checks: TLS handshake and NNTP greeting on each public listener.

### 12 Maintenance jobs

A schedule an operator can copy, and what each job does.

| Interval | Job |
|---|---|
| Daily, automatic | Expiry at `articles.expire-at` (default 03:14 local). Check that it ran. |
| Daily | Glance at `gonn stats` or the dashboard; check alert state. |
| Weekly | Review `group control list`; review peer queues and refusal rates. |
| Monthly | Check retention against targets per buffer (`storage buffer list`); plan growth. Review reader accounts and peer logins; disable unused ones. |
| Per certificate renewal | Confirm the reload took the new certificate. |
| Quarterly | Rotate peer and management credentials and the metrics token. Test a restore (13). |
| On release | Upgrade (16). |

- Running expiry by hand: `gonn storage expire`, and when to.
- Moving the expiry time away from busy hours or backups.
- Housekeeping outside gonn: log rotation (journald), disk space alerts, OS updates.
- Running jobs from cron or systemd timers as the daemon user, with an example timer.

### 13 Backup and recovery

- What must be backed up: `site.yaml`, `storage.yaml`, `readers.yaml`, the peers directory (credentials, subscriptions, queues), TLS material, `metadata.sqlite`.
- What is usually not worth backing up: buffers (large, refilled by the feed), with the trade-off spelled out.
- Taking a consistent SQLite copy while the daemon runs. **(gap: no built-in backup command; document the SQLite online backup with `sqlite3 .backup` or a brief stop.)**
- Crash recovery: what gonn does on restart after a crash, what a process crash and a power loss can lose (sync round, reservation), the disagreements between the stores a power loss can leave and how each is handled, why buffers and `metadata.sqlite` must be restored from the same moment, and how to verify the site afterwards.
- Disk loss: rebuilding a site from backup, re-creating buffers, catching up from peers.
- Moving a site to a new host.

### 14 Performance tuning

- Where time goes: filing writer, sync rounds, outbound windows.
- What the sync round costs: throughput against the commit before it, round and database sync times, and reader post latency under load.
- `GONN_THREADS`, `GONN_INGEST_WORKERS`, `GONN_MAX_SESSIONS`, `GONN_METADATA_READERS`, `GONN_WRITE_BATCH`, `GONN_OUTBOUND_WINDOW`: when to change each, and the metric that tells you.
- The opt-in load test (`GONN_LOAD_ARTICLES`) as a capacity check on new hardware.
- Linux versus macOS sync behaviour.
- Source: the measurements and status notes in `developer/improvement-plan.md`.

### 15 Security

- Threat model in a page: who can reach which listener, and with what credential.
- Separate credentials: peer login, peer-management accounts, reader accounts, metrics token, control socket.
- File ownership and modes for the site directory, credentials, keys, and the control socket.
- The plain metrics listener has no authentication; keep it on loopback or a private network.
- Exposing the management HTTPS listener and the web app.
- Systemd hardening options (from 03).
- Cancel-Lock and withdrawal: what gonn honours and why.
- Login defences: uniform cost, slot wait, session limits, delay and lockout, the `GONN_LOGIN_*` settings, a fail2ban filter, and the shared-NAT risk.
- Moderated groups: what the mail contains, TLS to the mail server, the password file, approvals that cannot be verified, limits against abuse.
- Argon2id parameters and why; identity by login, not address; no PGP; no transit crosspost limit.

### 16 Upgrading

- Build or fetch the new binary, stop, replace, start. What migrations run on startup (metadata schema, cursor versions, discarded withdrawal queues).
- Reading release notes. **(gap: no changelog yet.)**
- Rolling back: which upgrades are one-way.

### 17 Troubleshooting

Symptom-first entries, each with how to confirm it and how to fix it.

- A peer cannot connect or authenticate (TLS mode mismatch, wrong port, name mismatch, credentials).
- Articles arrive but are refused (not carried, too old, too large, duplicate).
- Outbound queue grows (peer down, paused, refusing, window too small).
- `reload` fails.
- Readers see empty groups (empty group policy, group not carried, buffer wrapped).
- Posts are rejected (crosspost limit, post limit, not allowed, `Approved`).
- Posts to moderated groups fail, arrive twice, or never appear; status `n` although mail is set up.
- The control socket refuses commands (wrong user, permissions).
- High filing time, slow syncs or slow reader posts.
- Admission paused or stopped (`low_space`, `disk_full`, `failed`), and a failed buffer or peer queue.

## Handouts

Handouts are written for someone who does not run gonn. Each starts with a short block of placeholders (`<site name>`, `<host>`, `<port>`, `<contact>`) that the operator fills in before sending. No jargon beyond what the recipient needs.

### For peer administrators

- **`peering-request.md`**: what we are, our Path identity, addresses, TLS modes, and contact; what we need from them for each direction; how credentials will be exchanged. Includes an email template for proposing a peering, and the matching checklist the operator keeps (link to handbook 08).
- **`feed-subscription.md`**: how a downstream peer views and changes the groups it receives. Signing in to the web app with peer name, username, and password; reading allowed, requested, and effective patterns; pattern syntax; the stale-draft reload. The same through the API with `curl` (`GET`, then `PUT` with `If-Match`), with the 412 and 428 cases. How to unsubscribe from a hierarchy, and how to ask the operator to widen the limit. Note that changes affect new articles only.
- **`depeering.md`**: how either side ends a feed cleanly, in which order, and what happens to queued articles.

### For readers

- **`getting-started.md`**: what a news account is, the server name, ports for implicit TLS and STARTTLS, username and password, and setup steps for common newsreaders (Thunderbird, slrn, tin, a mobile client). Which groups they can see and why some may be missing.
- **`posting.md`**: posting rules (carried and permitted groups; crosspost and post limits), what `240` means for a moderated group, what headers the site adds and what they reveal (hostname and address in `Injection-Info`), Message-IDs, the abuse contact.
- **`cancel-and-supersede.md`**: how to cancel or replace one's own post, the 30-day ownership window, and that cancels are requests other sites may ignore.

### For moderators

- **`approving.md`**: what a wrapped submission looks like and how to unpack it, what to check, how to post the approved article under its original Message-ID, how to decline, and that plain mail is available on request.

## Reference

Reference pages are exhaustive and terse. Where possible they are generated or checked against the code so they cannot drift:

- `cli.md`: generate from the cobra command tree (`github.com/spf13/cobra/doc` or a small `gonn` subcommand hidden from help). Until then, write by hand from `main.go`, `control.go`, `operator.go`, `peer_commands.go`, `peer_users.go`, `subscription.go`, `storage_commands.go`, `reader_commands.go`, `groups.go`, `control_message.go`, `expiry.go`.
- `site-yaml.md`: from `internal/site/site.go` and the setter switch in `internal/site/settings.go`. For each key: type, default, whether `config set` can change it, and whether it needs a restart.
- `environment.md`: from `internal/site/runtime.go`.
- `metrics.md`: from `metrics.go`; a test could assert that every exported series is documented.
- `management-api.md`: from `management.go` and `management_subscription.go`; the existing README section is the starting text.
- `glossary.md`: the operator-facing subset of `developer/done/2026-11-29-gonn/GLOSSARY.md`.

## Conventions

- Markdown rendered by GitHub; no site generator for now. If one is added later, the layout above maps directly onto MkDocs or Hugo.
- Same voice as the top-level README: short declarative sentences, present tense, second person for instructions.
- Examples use `--site /var/lib/gonn`, daemon user `gonn`, site `news.example.net`, peers `upstream.example.org` and `downstream.example.com`, and reserved addresses (RFC 5737, RFC 3849).
- Every command in a code block is one an operator can paste. Show output only when the reader must interpret it.
- A fact lives in one place. Chapters link to reference entries and to the pattern syntax in 07 instead of restating them.
- Every chapter ends with "See also" links.
- When a feature changes, update the handbook and reference in the same commit.

## Writing order and status

Order follows what a new operator needs first, then what a running site needs.

| # | Page | Depends on | Status |
|---|---|---|---|
| 1 | `handbook/README.md`, `01-concepts.md`, `reference/glossary.md` | — | written |
| 2 | `03-installing.md`, `04-tls.md`, `examples/systemd/`, `examples/tls/` | 1 | written |
| 3 | `05-configuration.md`, `reference/site-yaml.md`, `reference/environment.md` | 2 | written |
| 4 | `06-storage.md`, `reference/storage-yaml.md` | 3 | written |
| 5 | `07-groups.md` | 3 | written |
| 6 | `08-peers.md`, `handouts/peers/peering-request.md`, `depeering.md` | 4, 5 | written |
| 7 | `09-subscriptions.md`, `handouts/peers/feed-subscription.md`, `reference/management-api.md` | 6 | written |
| 8 | `10-readers.md`, `handouts/readers/*`, `handouts/moderators/approving.md` | 5 | written |
| 9 | `11-monitoring.md`, `reference/metrics.md`, `examples/prometheus/` | 3 | written |
| 10 | `12-maintenance.md`, `examples/systemd/gonn-report.*` | 4, 9 | written |
| 11 | `13-backup-and-recovery.md`, `16-upgrading.md` | 4 | written |
| 12 | `02-planning.md`, `14-performance.md`, `15-security.md` | most of the above | written |
| 13 | `17-troubleshooting.md` | all | written, grows over time |
| 14 | `reference/cli.md` (by hand from `--help`; generate later), `reference/site-directory.md`, `reference/peer-files.md`, `reference/nntp-responses.md` | — | written |
| 15 | Slim the top-level `README.md` to a quick start with links into `docs/` | 1–9 | done |

## Gaps found while writing

Operators will ask about these. The handbook documents the workaround; each is a candidate for `developer/` follow-up.

- No container image.
- No command to import a carried-group catalogue from an upstream's `active` file (chapter 7 shows an `awk` workaround).
- No way to place individual buffers on different filesystems; all live in `paths.storage`.
- No PGP verification of `newgroup`, `rmgroup` and `checkgroups` control messages.
- No command to forget the serial of an applied `checkgroups`.
- No bulk reader provisioning (chapter 10 shows a shell loop).
- The reader service lacks `NEWNEWS`.
- No operator command to cancel a reader's post (chapter 10 describes acting as the account).
- gonn has no tool for moderators. They read mail, and post with their own software or the small program in the handout.
- An article in a moderated group can be cancelled only by the account that posted it approved, not by another account that moderates the group (chapter 10).
- gonn cannot check that an `Approved` header is genuine (chapter 15).
- No log line when an article from a peer is refused for lack of `Approved`; only the `rejected` count shows it.
- No built-in backup of the metadata database and configuration.
- No way to recreate an empty buffer for an existing site; a configuration-only restore borrows `default.cycbuff` from a temporary `gonn init` (chapter 13).
- Metadata schema upgrades are one-way; going back needs the database copy taken before the upgrade.
- No log level or format setting.
- The opt-in load test always creates its site under `/tmp`, so it cannot measure another disk without remounting.
- No log line when an outbound connection or login fails. A stuck outbound feed shows only as a growing waiting count (chapter 8).
- No early refusal of articles in uncarried groups: gonn rejects them only after transfer, and does not remember the rejection, so an upstream that sends too much costs bandwidth on every offer.
- `storage buffer drain` accepts an active buffer and empties it without confirmation; chapter 6 warns about it.
- No single command to delete a peer; removing both directions leaves an `inactive` peer and its directory.
- No Grafana dashboard (chapter 11 suggests a layout).
- Reader posts are not counted in `gonn_articles_total` or `gonn_accepted_bytes_total`, although the metric's help text says they are.
- No log line or metric when scheduled expiry succeeds, so an operator cannot confirm it ran.
- No changelog or release notes.
