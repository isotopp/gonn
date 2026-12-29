# Code review

The whole epic, from `9f81537a`, reviewed on 2026-12-29 after `main` was merged in, on two axes: the repository's standards and errors in the code, and the approved [stories](user-stories.md) with an eye on what strangers can do. [R-01](reports/R-01.md) has the details and the evidence. No JSON interface changed in a way that needs a new version.

## Fixed

| # | Axis | Finding | Resolution |
|---|---|---|---|
| F1 | Spec | A key that is revoked and past its expiry date counted as good, since GnuPG 1.4 names only the expiry. | For an expired key, gonn asks GnuPG for the list of keys, which says revoked first. `gonn group control key list` shows it. |
| F2 | Spec | Nested compressed packets in `X-PGP-Sig` kept GnuPG busy until the time limit. | Only one complete signature packet of RSA or DSA gets to GnuPG. |
| F3 | Spec | A message whose check fails could make every peer that has it lose its connection, again and again for an hour. | A check that runs into its limit puts a Message-ID off once. If GnuPG cannot start, gonn puts messages off for 5 minutes. |
| F4 | Spec | Each signed message cost a process, also with an unknown key. | Unknown keys and malformed signatures are found without one. |
| F5 | Spec | If the serial of the last `checkgroups` could not be read, a genuine message was dropped. | It waits for review. |
| F6 | Spec | Unsigned `Content-Type` and `Content-Transfer-Encoding` decide how the signed body is read. | If the body says something else without them, the message waits for review. |
| F7 | Standards | The log named waiting messages as gone when that could not be written. | It does not. |
| F8 | Standards | A GnuPG that hangs held up the stop of gonn. | A stop ends the wait of all but the two checks that run. |
| F9 | Standards | GnuPG was asked while the daemon's mutex was held, and at each `config set`. | It is asked without the mutex, and only if the program or the keys may have changed. |
| F10 | Standards | `doc.go`, the metrics and the CLI reference did not fit the code in places. | Corrected. |
| F11 | Standards | Several places wrote the same fields to the log. | One function does. |
| F12 | Spec | Readers did not see a group that a genuine message made or removed until the next command or reload. Found by the demo. | The daemon publishes the groups after each such change. `TestReadersSeeWhatGenuineMessagesChange` fails without it. |

## Kept

| # | Axis | Finding | Reason |
|---|---|---|---|
| K1 | Standards | The limits on how often a warning is logged look alike in several places. | Each is a few lines and guards a time of its own. |
| K2 | Standards | The names `matters` and `olderThanApplied`, and `Signature` with both `State` and `Rank`. | Judgement calls. The comments say what they are. |
| K3 | Standards | The migration compares with the literal `15`. | It is the version of that one step, and must not follow the constant. |

## Known limits

- A `Content-Type` that somebody takes out on the way cannot be seen. A description may then be missing or stay encoded.
- What INN does with those headers is from memory, and was not checked in its source.
- A revocation by a third party counts only if its key is in the keyring too.
- A stranger who names a real key ID costs one run of GnuPG, about 3 ms.
- No input was found that still makes GnuPG slow. That was a search, and no proof.

`make check` passes with the real GnuPG 1.4.23 on the merged result, `74dac424`.

## Load and memory

`tests/load-compare.sh` on 2026-12-29, three runs of each by turns on a machine at least 90 % idle, `0eae273f` (main) against `98ac9456` (this branch with main merged in). Medians: ingest 79,865 against 80,066 articles/s, with 10 million entries of history 81,029 against 80,887, relayed 40,409 against 39,648, accepted while relaying 57,037 against 54,711, CPU time while relaying 13.8 s against 14.0 s, articles of 64 KB 8,266 against 8,379.

**A flood of forged messages does not make memory grow without end.** Measured on Linux in the container image (4 CPUs), with GnuPG 1.4.23 and one session of ordinary articles beside the flood, 7 s for each round:

| Round | Ordinary articles | Checked and rejected | Deferred | Resident | Live Go heap |
|---|---|---|---|---|---|
| 4 flooding sessions | 23,008 | 9,362 | 0 | 307 MB | 148 MB |
| 20 | 7,554 | 6,257 | 61,618 | 319 MB | 150 MB |
| 20 | 7,863 | 6,468 | 61,539 | 328 MB | 150 MB |
| none, afterwards | 30,255 | 0 | 0 | 337 MB | 147 MB |

Resident memory had short peaks, up to 874 MB in this run. They are not from the check: a run in which gonn rejected the messages for their age, without GnuPG, had one of 944 MB.
