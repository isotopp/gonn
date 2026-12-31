# Refactoring: user stories

Status: approved in advance by the operator on 2026-12-30. Planning input: [findings](findings.md) R-01, R-02, R-03, R-04, R-09 and R-14.

## Problem statement

Whoever changes gonn, the operator or an agent, has to know several places for one rule. An action of the operator is in up to six. The spam desk is 2,600 lines in the package for commands, with the same question answered twice. What the terminal and the browser show of one article differs, and so does which address a reader may use. The next epics (a second factor, the audit log, stage 2 of the spam filter) add to exactly these places.

## Out of scope

- Any change of behaviour that is not named in a story. `v1` of the JSON interfaces, `site.yaml`, the names of actions and the formats on disk stay as they are.
- R-05 to R-08 and R-10 to R-13, see the [findings](findings.md#what-was-left-and-why).
- Speed.

## US-01: An address works in the browser if it works in gonn

As a reader, I want the newsreader to take the address that my settings took, so that I can post from a site with a short host name.

- `joe@intranet` can be set and used. `a..b@example.org`, `.a@example.org` and `joe@-x.example.org` are refused in both places, with a text that says why.
- The rules for addresses and for the names of peers, readers, groups and buffers each have one file of good and bad examples, which the tests of Go and of the web apps read.

Evidence: the example files fail in both suites if a rule is changed on one side.

## US-02: The terminal and the browser show the same article

As an operator, I want to see the same text of a suspicious article wherever I look, so that nothing is hidden from me in one of them.

- `gonn spam show`, `gonn spam list`, `gonn group control show` and the admin interface show an invisible character or a mark for the direction of writing in the same way, as `[U+202E]`.
- Quotes, signatures, attachments and articles inside the article look as they do today.
- The handbook says that the terminal does this too.

Evidence: one article with such characters in subject, sender and body, through all of them.

## US-03: An action is in one place

As a developer, I want to add an action of the operator in one place of `cmd/gonn`, so that I cannot forget its lock or that it must hold posts.

- One table has for each action its lock, whether it holds posts, and its function. The three switches and `changesReaderPostPolicy` are gone.
- An action that is described but not carried out, or the other way round, fails a test that reads the table and not the source.
- A test says for each action which lock it runs under and whether it holds posts.
- No action changes its name, its reply or its lock.

Evidence: the daemon tests pass unchanged.

## US-04: One frame for JSON calls

As a developer, I want reading a request and sending an answer to be there once, so that a fix reaches the readers' and the admin interface.

- Reading a body, its content type and size, sending JSON, 404 and 405, and the common headers are in one package below both.
- Sessions, limits, the rule for the origin and the texts of errors stay with each interface.
- The readers' interface sends the two headers that it lacked. The record of `v1` stays as it is.

Evidence: the tests for the promises and the record pass unchanged.

## US-05: The spam desk is a module

As a developer, I want the questions about hits and rules in a package of their own, so that stage 2 of the filter starts there and not in `cmd/gonn`.

- `internal/spamdesk` answers which hits there are, shows an article, tries and checks a rule, and changes the rules. Its interface takes typed values.
- List and find are one query, show and view are one view, each with a text for the terminal and data for the browser.
- `cmd/gonn` has the commands and one entry in the table for each action.
- What the commands print, apart from US-02, stays the same to the letter.

Evidence: the daemon tests for spam pass unchanged. The new package has tests without a daemon.

## US-06: No dead code

As a developer, I do not read code that nothing runs.

- `printable` in `pgpcontrol`, and the pending messages in `groups.yaml` with their move, are gone.
- What only tests use is in test files where one package needs it.

## Notes

- **Decided by Claude, confirmed by the operator on 2026-12-30:** the output of two commands changes (US-02); readers get two more headers (US-04); the spam desk moves now and not with stage 2 (US-05).
- Before the pending messages go: look at `groups.yaml` of the installed sites for `pending:`. **Done on 2026-12-30:** the operator looked at the installed site, and there are none. They can go.
