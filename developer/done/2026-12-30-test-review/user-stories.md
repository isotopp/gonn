# Tests: user stories

Status: approved in advance by the operator on 2026-12-30. Planning input: [findings](findings.md) Q-01 to Q-04, Q-07, Q-08, Q-13 and Q-16 to Q-22.

## Problem statement

Whoever changes gonn relies on a green suite. The suite is good, but a few rules that matter could break and it would stay green: the formats on disk, who may withdraw an article, which hashes count for a signature, and the keys and drafts of the newsreader. A few tests fail or are skipped because of timing, which teaches people to run them again instead of looking.

## Out of scope

- Any change of behaviour. If a new test finds a fault, it is reported and gets a ticket of its own.
- A number for coverage or for killed mutants as a goal.
- Rewriting tests that are good enough. Findings marked "when touched" have no ticket.
- The fuzz tests of Q-09: they are in the security epic.

## US-01: An update can read what is on the disk

As an operator, I want a changed format to be noticed before a release, so that an update does not cost me my articles.

- Files made by v0.10.0 are in the repository: a buffer, an article store, a segment of a peer's queue. A test opens and reads each.
- A changed magic string, key prefix or order of fields fails with a message that says what to do.
- The handbook says which stores hold a version and which do not.

Evidence: the three changes of the cross-check, tried again, each fail.

## US-02: Rules that guard something are tested

As a developer, I want to learn at once if I break a rule for articles, posts, cancels, signatures or logins.

- Message-IDs, mailbox lists, dates of posts, folded fields that are dropped, and the Path of relayed articles have tests with the limits.
- Cancel locks and keys have tests with good and bad examples. A key inside a nested comment does not count, and a test shows it.
- The good hashes and versions of signatures are written in the test, from the RFC.
- A login name of 64 bytes, and one of only continuation bytes, can be logged.

Evidence: the surviving mutants that the [report](reports/trials.md) lists as "missing test" are killed, or the ticket's report says why not.

## US-03: The newsreader is tested as a browser starts it

As a reader, I want my keys and my drafts to go on working after an update.

- Tests start `main.tsx`: a key opens an article, a key in a field does not, a draft survives a reload, leaving with unsent text asks, and a click gives the focus back.

Evidence: each of these, taken out of `main.tsx`, fails a test.

## US-04: A red test means a fault

As a developer, I do not want to run a test again to find out whether it meant it.

- No lost race is reported as a skip. The tests of the wrap sweep decide when it runs.
- No test waits for the name of an unexported function.
- `TestWebStorage`, the `wrap_sweep` case and the test of commands during a held filing pass 50 times in a row on a busy machine.

## US-05: New tests follow the same rules

As a developer or agent, I want one short page that says how tests are written here.

- `developer/testing.md` has the rules, and `AGENTS.md` links it.
- `make mutate PKG=./internal/article` shows which mutants live. It is not part of `make check`.

## Notes

- **Decided by Claude, confirmed by the operator on 2026-12-30:** no version number in the article store and the queues yet, but a corrected sentence in the handbook (US-01).
- `make test` must not get slower. The trials added 210 lines without a measurable difference.
