# Code review

The whole epic against `main`, reviewed on 2026-12-29 on two axes: the repository's standards, and the approved [stories](user-stories.md) with an eye on what strangers can do. [review-fixes.md](reports/review-fixes.md) has the details and the evidence. No JSON interface changed.

No way was found by which an address gives more than feeding, and none by which a password is asked for, accepted or sent without TLS, also while a peer changes between legacy and login.

## Fixed

| # | Axis | Finding | Resolution |
|---|---|---|---|
| F1 | Spec | One legacy peer could take all NNTP sessions without a credential, and a paused one too. | Each legacy peer has at most a quarter of `GONN_MAX_SESSIONS`. Sessions of a paused one count among those that wait for a login. |
| F2 | Spec | The outgoing feed could reach another host through a DNS search domain, with no certificate to notice. | A name with a dot is looked up only as it is written. |
| F3 | Spec | The DNS of one peer could take away the fixed address of another. | An address or network that is set wins over a name. |
| F4 | Spec | A DNS answer could have any number of addresses. | More than 32 count as a failed lookup. |
| F5 | Both | Link-local, multicast and broadcast addresses were taken from the operator, but not from the DNS. | One rule for both: none of them. |
| F6 | Spec | The zone of an IPv6 address could bring control characters to the terminal. | Only names of interfaces are taken. |
| F7 | Standards | Four tests passed or hung with broken code, and one asked the real DNS. | Corrected; each was seen to fail with the code broken. |
| F8 | Standards | Comments that no longer fitted, a condition written out six times, and names used twice. | Corrected. |

## Kept

| # | Axis | Finding | Reason |
|---|---|---|---|
| K1 | Spec | A session that is open stays open when the DNS moves the name away. | The approved plan: gonn asks once, when the session connects. A change of the peer by the operator ends it. |
| K2 | Spec | "No such name" counts as a failed lookup, so the last addresses hold for a day. | US-03 says so for failed lookups, and a broken zone gives the same answer. |
| K3 | Standards | Three checks of host names, and several locked log buffers in tests. | The rules differ, and each is a few lines. |

## Known limits

- That the outgoing feed asks for the name as written has a test for the name, and none with real search domains.
- If a peer is paused in the middle of a `TAKETHIS`, the article is stored, but the connection closes before the reply. That is so for every peer, and was before.
- Not tried: port 119 itself, IPv6 between two hosts, INN 2.6 and 2.7, and which container networks keep the address of the client.

## Load

`tests/load-compare.sh` on 2026-12-29, three runs of each by turns on a machine about 90 % idle: `0c5b6d39` (main), `86784a8f` (legacy feeds) and `e594608f` (unknown groups with legacy feeds). Medians:

| | main | legacy feeds | and unknown groups |
|---|---|---|---|
| Ingest, 2 KB, articles/s | 85,857 | 86,001 | 85,133 |
| The same with 10 million entries of history | 81,565 | 82,501 | 81,354 |
| Relayed, articles/s | 40,850 | 40,763 | 40,100 |
| Accepted while relaying | 59,579 | 58,643 | 58,713 |
| CPU time while relaying | 14.5 s | 14.5 s | 14.6 s |
| Ingest, 64 KB, articles/s | 8,438 | 8,255 | 8,364 |

All within 2 %, which is what single runs differ by.
