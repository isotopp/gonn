# Security review

Review date: 2026-12-13, at commit `524d0e6` (the package-split merge).
Scope and threat model come from the "Security review" section of
the improvement plan (`developer/improvement-plan.md`, last at `ba87992`): an
internet-facing Usenet server with transit peers and readers.

This is the planning input for the epic. The operator picks which
findings to act on, and those become `user-stories.md`. Findings are
ranked by what an outside attacker gains, most serious first. "Check"
items are questions the review could not settle by reading; each
names the evidence still needed.

## Findings

### S1. Unknown login names fail fast, so login names can be enumerated

Every login path skips the Argon2id hash when the name is unknown.
A wrong password on a real name costs about 64 MiB of memory and tens of
milliseconds; an unknown name returns at once. The timing gap tells an
attacker which names exist.

- Readers: `internal/nntp/access.go:71-79` returns before `password.Verify`
  when the account is missing or disabled.
- Inbound peers: `internal/peers/registry.go:155-158`.
- Management logins: `internal/management/management.go:244-250` returns
  401 before taking a hashing slot.

Fix: verify against a fixed dummy verifier when the name is unknown or
disabled, so every attempt costs one hash. The management path should
take the hashing slot for unknown names too.

### S2. No limit on login attempts across connections

`maxFailedLogins` (3) ends a session (`internal/nntp/session.go:23`,
`:230-233`), but a new connection starts again at zero. Nothing counts
failures per source address or per login name, on NNTP or on the
management API (`management.go:259`). An attacker can guess one reader
password for as long as they like, at about 3 guesses per connection.

Fix: count failures per source address and per name, with a delay that
grows after repeated failures and a short lockout. Log failures with the
source address, so an operator can use fail2ban.

### S3. A few connections can lock out every legitimate login

Each NNTP service allows `maxNNTPAuth` (4) concurrent password checks
(`internal/nntp/service.go:21`, `:112`). When all four are busy, the
next `AUTHINFO PASS` gets `400` and the session ends
(`session.go:197-202`). Management has the same shape
(`management.go:252-258`). Four attackers who keep sending wrong
passwords keep the slots full, and peers and readers can't log in.
Because of S1, an unknown name frees its slot at once, so the attacker
needs real names. S1's fix makes every name hold a slot for a full
hash, so the two fixes have to land together.

The session limit has the same problem. `GONN_MAX_SESSIONS` (default 128,
`internal/site/defaults.go:15`) counts unauthenticated sessions, and each
may sit for `nntpLoginTime` (20 s, `session.go:20`) before it is closed.
128 idle connections from one address fill the transit service and
block every peer. When the limit is reached, the connection is closed
without a greeting (`service.go:241-243`; see also conformance).

Fix: a per-address limit on unauthenticated sessions, a smaller share of
the limit for sessions that have not logged in, and a hashing slot that
waits briefly instead of failing at once. On transit, optionally accept
connections only from the configured peers' addresses (INN's
`incoming.conf` model).

### S4. Group control messages pile up without a limit

`rememberGroupControl` (`internal/admission/control_message.go:231-250`)
adds every new `newgroup` or `rmgroup` from any feed to the pending list,
then rewrites all of `groups.yaml` (`:254-262`). Nothing caps the list
or checks who sent the message. A peer, or anyone upstream of a peer,
can send thousands of distinct controls. The file grows without limit
and each control costs a full rewrite, so the total work is quadratic.

Fix: cap the pending list and drop the oldest entries, keep at most one
pending entry per group, and consider keeping pending controls out of
`groups.yaml`. Check: should a control be signed (PGP, like INN's
`control.ctl`) before it is even listed? Probably not for this epic,
but say so in the handbook.

### S5. Internal errors go to readers in 441 replies

`internal/nntp/post.go:33` and `:54` append `err.Error()` to
`441 Posting failed:`. Validation messages there are fine. A storage or
SQLite failure, though, can expose file paths and internal state to any
authenticated reader. Fix: send fixed text for anything that is not a
validation error, and log the details.

### S6. The plain-HTTP metrics listener reveals peer names and traffic

`metrics.enabled` serves `/metrics` without authentication
(`internal/management/metrics_http.go:55-87`). The output includes every
peer's name as a label, plus per-peer queue depth and reply counts
(`internal/management/metrics.go:25-35`). The default address is
loopback (`internal/site/site.go:114`), but an operator who binds it to
`0.0.0.0` for a remote Prometheus also tells the internet who peers with
the site and when a peer is down. Fix: document what the listener
reveals, and warn at startup when it binds a non-loopback address.

### S7. File and path handling

- `metrics.token-file` and `tls-ca` resolve through `sitefile.Path`,
  which returns absolute paths unchanged (`internal/sitefile/sitefile.go:8-15`).
  Only the operator sets them, so this is not an escalation. But the
  token file's mode is never checked (`metrics_http.go:34`): a
  world-readable token file is accepted without a warning. Check the
  mode and owner the way `checkSocketDir` does (`cmd/gonn/control.go:40-50`).
- Outbound peer passwords are stored in plain text in the peer files
  (`internal/peers/registry.go:50-58`). That is unavoidable for a client
  credential. The files are written 0600 by `sitefile.ReplaceYAML`. Check
  that a reload refuses, or warns about, a peer file the operator has made
  group- or world-readable.
- `sitefile` replaces files with a rename but never syncs the directory
  (`internal/sitefile/atomic.go:80-85`). After a crash the old file can
  come back. That is a durability problem, not a security one; it is
  listed so it isn't lost.
- The control socket is done well: a private directory owned by the
  daemon user, `O_NOFOLLOW` on the lock file, a size-limited JSON decoder,
  a request deadline (`cmd/gonn/control.go:40-130`). No finding.

### S8. TLS settings are the Go defaults, and certificate reload isn't checked

All listeners and the outbound client set `MinVersion: tls.VersionTLS12`
and nothing else (`internal/nntp/service.go:102-105`,
`internal/management/management.go:135-138`, `internal/outbound/nntp.go:77`).
Go's default suites are good, so this is acceptable. Check, with a TLS
scanner against a running daemon:

- the protocol versions and suites actually offered;
- that `reload` puts a replaced certificate into service for new
  handshakes, since `GetCertificate` is used;
- that an outbound peer with neither `tls-ca` nor a public CA is refused,
  and that `tls-name` cannot turn verification off.

There is no `InsecureSkipVerify` anywhere in non-test code. Good.

### S9. Article handling

Static reading found no injection path. Each point below needs a test
before it counts as settled:

- Header parsing uses `net/textproto` (`internal/article/article.go:37-48`)
  and rejects duplicate key headers. Check how bare CR, bare LF, NUL and
  8-bit bytes in header names and values are handled, and that a header
  injected through a continuation line cannot add a second `Path`,
  `Xref` or `Control` header after the parse.
- Reader posts may not carry `Path`, `Xref` or `Injection-Info`
  (`internal/article/injection.go:67-78`). `Control` and `Supersedes`
  are refused as ordinary posts (tested in the INN posting fixture).
- Outbound rewrites only `Path` and `Xref` (`internal/outbound/article.go:26-60`).
- The transit crosspost limit: `crosspost-limit` applies only to reader
  posts (`internal/admission/post.go:70`). A peer can send an article to
  thousands of groups, and filing makes one row per carried group. That
  is normal for transit; INN has no default limit either. Decide whether
  transit should have a separate, larger limit.
- Withdrawal by cancel and supersede: authorisation is through
  `Cancel-Lock` and post ownership (`internal/withdrawal/`), and the
  stock INN parity cases passed (T-21B). No new finding.

### S10. Reader passwords: Argon2id parameters are adequate

`internal/password/password.go:14-22`: Argon2id, m = 64 MiB, t = 3,
p = 1, 16-byte salt, 32-byte key, constant-time compare. That meets
RFC 9106's second recommended option apart from p (4 recommended; p = 1
is fine for a server and keeps memory per login bounded). The cost
matters for S3: four parallel hashes take 256 MiB. Keep the parameters,
and record the reason in the handbook. The prefix is checked as an exact
string, so changing the parameters later needs a migration path:
accept old verifiers and rehash on the next successful login.

### S11. Dependencies have not been scanned

`govulncheck` is not installed, and the vendor tree has never been
scanned. Run `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`.
That needs network access to the vulnerability database. Add a
`make vulncheck` target. It stays manual, since there is no CI
(decision 2026-12-11). Dependencies: `golang.org/x/crypto v0.58.0`,
`modernc.org/sqlite v1.63.0`, `cobra v1.10.2`, `yaml/v3 v3.0.6`.

### S12. Management API and the subscription app (checked, minor)

- HTTPS is required (`management.go:236-239`), responses are `no-store`,
  the request body has a size limit (`subscription_api.go:207`), and
  edits need an exact `If-Match`.
- A peer's login can only read or change that peer
  (`management.go:263-266`), but the 403 for another peer comes after
  password verification. A correct password for peer A, used against
  peer B's URL, gets 403 rather than 401. That only tells the user
  something they already know. No change needed.
- The app's CSP (`internal/management/app.go:37`) is strict: no inline
  script, no framing, no form posts. Check that the built `web/dist`
  needs nothing outside `'self'`.

## Proposed order

1. S1 and S3 together: dummy verification, then slots and per-address
   limits. They share code and tests.
2. S2: failure counting and logging.
3. S4: bounded pending controls.
4. S5, S6, S7: small, independent fixes.
5. S8, S9, S11: the checks, done as tests or scans. Each produces either
   a no-finding note or a new finding.

## Out of scope

- Denial of service by bandwidth. That is a job for the network.
- PGP verification of control messages.
- Privacy and retention of logs and posting identities. That is a
  separate later review in the improvement plan.
