# Review of T-01 to T-05

Reviewed on 2026-12-30: `main` (`e597fcd7`) to `work/security` (`63c61be7`). The coordinator read all changes. Somebody else, who had written none of it, reviewed the Go part (T-01 to T-04) and tried each suspicion; the newsreader (T-05) was read by the coordinator only.

## Findings and what became of them

| Finding | Result |
|---|---|
| A `checkgroups` without a good signature kept its place in a full review list if its scope had one carried group, so a flood could still fill the list for good | **Fixed** in `7c63c15f`: each one gives way to messages with a good signature and to those about single carried groups |
| A waiting `checkgroups` lost its place although its groups were carried by now. New in T-04 | **Fixed** in `7c63c15f`: the order is worked out again after the groups change. That takes about 0.4 s for the largest list, once |
| With a very high limit of files, web connections could take 11 GB of memory | **Fixed**: at most 16,384 |
| A daemon test counted on 400 connections within a minute | **Fixed**: it stops at the first refusal |
| The limit of 100 marks of a quotation was not documented | **Fixed** in the reference of the readers' interface |
| Each entry of the review list costs more, the longer the list is | **Fixed** later, by T-16. It was so before |
| The tests of time allow 1 to 5 s, and US-02 and US-04 ask for 0.1 s | **Left on purpose**: they catch a time that grows with the square, and do not fail on a busy machine |

## What was checked

- All parts of `make check`, and the web tests (1,272), on the merged result. `TestCommandsGiveUpWhileAFilingIsHeld` was 0.1 to 0.2 s over its limit of 4 s while four suites ran at once; alone and in a full run of the daemon tests it passes, with the same times as on `main`. It is Q-08 of the test review.
- Load, two runs each: ingest 49,200 and 49,400 articles/s before, 51,400 and 53,900 after; relaying 23,300 and 27,000 before, 25,600 and 29,000 after. This was before the last two merges, which do not touch that path.
- The trial over NNTP: another peer waits at most 0.27 s, and 19 to 23 s before.
- 6,250 random changes of the review list, and up to a million random inputs for the functions that were rewritten: the same results as before, but for what was changed on purpose.
- Chrome and Firefox, against a small server that plays gonn.

## Not checked

- Linux, amd64, the race detector over the whole suite, and the container.
- A real reverse proxy, and real addresses other than loopback.
- Safari itself, phones, and the changed pages of the admin interface in a browser.

# Second review: T-06, T-07, T-10 and T-12 to T-16

Reviewed on 2026-12-30: `63c61be7` to `850074cc`, by somebody who had written none of it and tried each suspicion.

| Finding | Result |
|---|---|
| Over NNTP, a device with an old password that hangs up and tries again leaves sessions waiting in line. They take all places before login of its address, and others behind it are refused: 13 to 27 of 30 logins, and none in v0.10.0. **New in T-06** | **Fixed** |
| Over NNTP, guesses under way are still checked after the lockout began. New in T-07 | **Fixed** |
| In a browser without `Intl.Segmenter`, the answer to an article with a very long run fails. New in T-15 | **Fixed** |
| The ADR says "one attempt per 30 s": it is for each name, and about | **Fixed** |
| The errors for clients say to wait a minute, and an answer can take 100 s | **Fixed** |

**Found right:** no lost places or negative counts in 200 random runs; the review list the same as before in 26,678 lines of output; the upgrade to schema version 21; the order of the locks; the commits of the pinned actions; the commands of the handbook. The race detector is clean for the packages that changed.

# Third review: T-08, T-09, T-11, logins and accounts

Reviewed on 2026-12-30: `850074cc` to `e2ffc9d1`, by somebody who had written none of it. **Nothing high or medium:** no deadlock, no lost place, no lost or repeated article. The race detector is clean for nntp, searchlimit, outbound, loginguard, weblogin, nntpwire and admission.

| Finding | Result |
|---|---|
| A new test fails in 1 of 6 runs, since it reads before the connection is closed | **Fixed** in `55d62253`: 480 of 480 runs pass |
| A client that sends its commands and then ends its side gets `403` or half a list from long ranges. New in T-09 | **Fixed** in `7130f204`. A client that has gone looks the same, so its command now waits up to 10 s in line |
| Three rules that no test holds: the network with the most sessions gives way; a failed command gives its turn back; a displaced legacy session gets no new place | **Fixed** in `7130f204`: a test for each, tried by taking the rule out |
| A peer that uses its whole share waits up to three minutes after a broken line. The reference said so only for a peer with one session | **Fixed** in the reference |
| Four sentences in the documents were not exact | **Fixed** |

# Linux

Run on 2026-12-30 with `e2ffc9d1`: Fedora CoreOS 43, arm64, SELinux enforcing, not as root.

- **The test suite passes,** but for the test above, which failed there in 94 of 100 runs.
- **The image** passes `TestImage` rootless, and runs as a service with the example unit, without any capability.
- **The example of the systemd unit** is in order.
- **The upgrade from v0.10.0** keeps all data: 58 NNTP answers and 10 outputs of commands are the same. v0.10.0 then refuses the store with a clear message, and going back with the backup works.
- **The hooks for the certificate** had two small faults, fixed in `253a4a9a` and tried on Linux: a key could land in a directory behind a link, and a missing file gave the wrong reason.

**Not checked:** amd64, the published image as the start of the upgrade, a real certbot or Apache, the firewall rules of chapter 18.

**Speed,** three runs each in turn with v0.10.0: ingest 67,700 to 69,700 articles/s before, 69,400 to 69,500 after; relaying 29,300 before, 27,000 to 29,400 after.

# Race detector over everything

Run on 2026-12-30 with `7fca0aaa`, on macOS, with the daemons built for it too. **No data race.**

Eleven tests failed there, all at a time limit: nine daemon tests at the 5 seconds of the control socket, one for the overview, one for the time of hostile articles. The last one failed when it was slow once, and now fails only if it is slow three times in a row (`108248ca`).

**Other work on the machine was not the whole cause.** With nothing else running, seven daemon tests failed in the same way, and none on `main`. gonn is as fast as before: `gonn peer inbound set` takes 0.12 s in both, and 1.8 s with the detector. But the new tests of logins check real passwords, which the detector makes slow, and the daemon tests ran beside them. `make test-race` now runs them one after the other (`26ce96ba`). **With that, everything passes** on 2026-12-31, in 12 minutes.

`govulncheck` finds nothing that gonn calls.
