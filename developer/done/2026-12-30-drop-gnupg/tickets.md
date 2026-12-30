```mermaid
flowchart TB
  T01["T-01: Check signatures in Go"]
  T02["T-02: Revoked, expired, subkeys"]
  T03["T-03: Compare with GnuPG"]
  T04["T-04: Security review"]
  T05["T-05: Switch over"]
  T06["T-06: No queue"]
  T07["T-07: Image without GnuPG"]
  T08["T-08: Fresh keys in a release"]
  T09["T-09: Refresh command"]
  T10["T-10: Refresh in the browser"]
  T11["T-11: Handbook"]
  T01 --> T02
  T02 --> T03
  T02 --> T04
  T03 --> T05
  T04 --> T05
  T05 --> T06
  T05 --> T07
  T05 --> T09
  T08 --> T09
  T09 --> T10
  T06 --> T11
  T07 --> T11
  T10 --> T11

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07,T08,T09,T10,T11 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Check signatures in Go](#t-01) | US-01 | none | `371b6905` |
| 🟢 [T-02: Revoked, expired, subkeys](#t-02) | US-01, US-04 | [T-01](#t-01) | `371b6905` |
| 🟢 [T-03: Compare with GnuPG](#t-03) | US-02 | [T-02](#t-02) | `4b174ac8` |
| 🟢 [T-04: Security review](#t-04) | US-01, US-02 | [T-02](#t-02) | `5986b711` |
| 🟢 [T-05: Switch over](#t-05) | US-03 | [T-03](#t-03), [T-04](#t-04) | `95edbd47` |
| 🟢 [T-06: No queue](#t-06) | US-04 | [T-05](#t-05) | `95edbd47` |
| 🟢 [T-07: Image without GnuPG](#t-07) | US-03 | [T-05](#t-05) | `6fc5d788` |
| 🟢 [T-08: Fresh keys in a release](#t-08) | US-06 | none | `73a3651a` |
| 🟢 [T-09: Refresh command](#t-09) | US-07 | [T-05](#t-05), [T-08](#t-08) | `36e1caff` |
| 🟢 [T-10: Refresh in the browser](#t-10) | US-03, US-07 | [T-09](#t-09) | `36e1caff` |
| 🟢 [T-11: Handbook](#t-11) | US-05 | [T-06](#t-06), [T-07](#t-07), [T-10](#t-10) | `f5b0045a` |

Status: approved in advance by the operator on 2026-12-30. The stories are in [`user-stories.md`](user-stories.md).

## Integration

- Branch `work/drop-gnupg`, started from `work/log-admin-logins` at `8859e827`, so the log line for logins of admins comes along.
- Code is written test first, and a ticket is done when its criteria hold and its tests and `make check` pass on the merged result; `make web-test` too if `web/` changed. Tests are fast package tests where possible. No test in `make check` uses the network or GnuPG at the end.
- Each ticket leaves a report in `reports/` and updates the references that the docs tests compare with the code. T-11 writes the handbook.
- **Side by side:** T-08 beside T-01 to T-04; T-03 beside T-04; T-07 beside T-06 or T-09. **One after the other:** T-06 and T-09 both change `cmd/gonn/control*.go`.
- The epic ends with the code review, `demo.md` and `CHANGELOG.md`, then `make vulncheck`, `make image-test` and `make relay-load` against v0.9.1. After it comes the release, v0.10.0: `site.yaml` changes its version, and a metric goes.

<a id="t-01"></a>

### T-01: Check signatures in Go

In `internal/pgpcontrol`, beside the program: a check of the signature of an article against parsed keys, with the same `Result`.

- RSA (algorithms 1 and 3) and DSA, signatures of versions 3 and 4, classes 00 and 01, with MD5, SHA-1, SHA-224, SHA-256, SHA-384 and SHA-512.
- A hash that is not supported, RIPEMD-160 included, gives `Unchecked` with a reason.
- For version 4: a signature past its date is bad; an unknown critical subpacket gives `Bad`, as with GnuPG; the time of signing must be in the signed part.
- A signature from before its key was made is not good.

Evidence: the real messages, each also altered in header, body, signature and key; DSA and each hash with signatures made in the test; truncated and random packets.

<a id="t-02"></a>

### T-02: Revoked, expired, subkeys

- The self-signatures of a key are read and checked when the key is read, not for each message: revocation of the key, end date, subkey bindings with their back signature and key flags, revocation of a subkey. One that does not check is ignored.
- Revoked is bad, also if expired. Expired is good with `KeyExpired`.
- A function gives the state of each key and subkey, as `KeyStates` does today.
- Import refuses RSA keys below 1024 and any above 16384 bits. A keyring that has one still loads, and its messages are `Unchecked`.
- The number of signatures checked per key is bounded, since keys have hundreds of foreign ones. Foreign ones cost nothing.

Evidence: the keyrings in `testdata/made`; made keys for a forged and a foreign revocation, a subkey without binding, back signature or flag, and each end date.

<a id="t-03"></a>

### T-03: Compare with GnuPG

- A test that runs only when it is told where GnuPG 1.4 and the archive are: it takes every signed message, unaltered and altered, and compares outcome, fingerprint and time of both checks. The same for the made cases, and the key states of all keys in `PGPKEYS`.
- `comparison.md` has the counts and each kind of difference with its reason. None where gonn accepts and GnuPG does not.
- Cases that differ or are rare become fixtures with their expected answer.

Evidence: `comparison.md`. This is research: the test goes with the program in T-05.

<a id="t-04"></a>

### T-04: Security review

- A reviewer who did not write the code looks for ways to have a forged message accepted, a revocation overlooked, or gonn crashed or kept busy: length fields, PKCS #1 padding, small exponents, DSA ranges, confusion of versions, key IDs that collide, subkeys of others.
- A fuzz target for signatures and one for keys, run for some minutes by hand.
- `security-review.md` has findings and their resolution.

<a id="t-05"></a>

### T-05: Switch over

- `controlkeys.Checker` uses the new check with the keys in memory. `program.go`, the reading of GnuPG's answers and all stand-ins in the tests go.
- `controls.check-signatures` replaces `controls.gpg`; variable `GONN_CONTROLS_CHECK_SIGNATURES`; `true` by default; live; the web may change it. `site.yaml` version 3 with a migration: `gpg: off` becomes `false`, anything else is dropped. The old key and variable are refused with the name of the new.
- `gonn stats`, its JSON, the metrics and the log say whether messages are checked and why not, without a version of GnuPG.
- The daemon no longer asks each minute.

Evidence: migration tests for `off`, a path and nothing, with comments kept; the daemon tests with real messages, which no longer skip; a site with the check off before and after.

<a id="t-06"></a>

### T-06: No queue

- The check runs in place. The queue, the second try, `Temporary` and `Unfinished`, `Transfer.Apart` and its part of the NNTP pipeline go, with their replies, log lines and `gonn_control_messages_queue_full_total`.
- A genuine message by a key that is switched off while it is processed still has no effect.

Evidence: the present admission and transit tests, less those for the queue; a benchmark with a key of 4096 and of 16384 bits; `make relay-load`.

<a id="t-07"></a>

### T-07: Image without GnuPG

- The build stage, the program and its licence text go from `Containerfile`.
- `make image-test` has the image check a real message of `de.*` through gonn, and finds no `gpg1`.

Evidence: `make image image-test`, and the size before and after.

<a id="t-08"></a>

### T-08: Fresh keys in a release

- A package that knows for each key that comes with gonn its hierarchy, pattern, fingerprint, size, address and whether it starts on. It fetches over HTTPS with limits for size and time and finds the key in an answer that may have many.
- `make control-keys` writes `internal/controlkeys/keys/*.asc`. It stops, and writes nothing, if a fingerprint or size differs or a key is missing.
- `at`, `fr`, `nl` and `us` come along, off. `gonn init` and `group control key defaults` install them so.

Evidence: a test server with the same keys, a newer copy, another fingerprint, a missing key, too much and too slow; one real run.

<a id="t-09"></a>

### T-09: Refresh command

- `gonn group control key refresh [--output json]` has the daemon fetch the keys of the site that have a known address, outside its mutex, one refresh at a time.
- The same key: its packets are joined with those of the site, so nothing known is lost. Settings stay.
- Another key for the same hierarchy is reported with fingerprint, type and user IDs, beside the old one, and not installed. `--accept <fingerprint>` installs it with the pattern of the old one; on a terminal, gonn asks.
- An error of one source is reported and leaves the others.
- A line in the journal for each change.

Evidence: a test server for each case of US-07.

<a id="t-10"></a>

### T-10: Refresh in the browser

- The page "Control keys" has "Refresh the keys…": it says what will be asked where, shows the result for each key, and offers a new key with both fingerprints, to be confirmed as at an import.
- The switch `controls.check-signatures` can be changed on the settings page, and says what it does.
- Full access is needed. The admin log has it.

Evidence: page tests; an end-to-end test with a test server; a read-only admin, who is refused.

<a id="t-11"></a>

### T-11: Handbook

- US-05 as it stands: chapters 3, 5, 7, 11, 15, 16, 17 and 18, references, examples, `future-work.md`.

Evidence: the docs tests; a search for GnuPG in `docs/`.
