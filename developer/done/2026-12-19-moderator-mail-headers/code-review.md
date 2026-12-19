# Code review

Review of `epic/moderator-mail-headers` from `2f5c9782` (the approved stories) to `e14fa634` (all tickets merged), on 2026-12-19, in two separate passes: standards (AGENTS.md, the decisions in `developer/future-work.md`, the conventions of the packages, and a baseline of code smells) and spec (the stories, the tickets and ADR 0002).

## Standards

No documented standard is broken: no JSON interface changes, unit tests sit next to the code and are fast package tests, and every new function has a doc comment.

| Finding | Resolution |
|---|---|
| Folding with `strings.Fields` collapsed runs of blanks and tabs inside quoted names. | Fixed: `field` folds only before single blanks. Test: `runs of blanks`. |
| `wrapped`, `plain` and `TestWrappedMailHeader` repeated the 8-bit check and `ReadMessage`; `plain` did not check the line length. | Fixed: one `readMail` helper checks both for wrapped and plain mail. |
| `Mail` takes three adjacent strings (`from`, `to`, `site`). | Kept. It has one caller, and a struct for two site values would add a type for little. |
| `replacedFields` must match the fields `plainMail` writes. | Kept: the list sits next to the function, and the tests check that each field appears once. |
| Possible bugs: a post without the blank line, bare LF in the header, several `From` fields. | Not reachable: the article parser requires `\r\n\r\n`, refuses a bare CR or LF in the header, and requires exactly one `From` ([`article.go`](../../../internal/article/article.go)). |

## Spec

| Finding | Resolution |
|---|---|
| US-01: "no line of the mail is longer than 78 characters", but a name of 90 characters without a blank came out on one line of about 100. | Fixed: such a name is written as base64 encoded words of at most 61 bytes, which fold between. Tests: `a long name without a blank` for both forms, `a long name beyond ASCII`. |
| US-01: quoted names did not decode to the same text. | Fixed with the first standards finding. |
| A post with two `Reply-To` fields gets `From`, which the docs did not say. | Fixed: the CLI reference says "if it is one field that parses". |
| Chapter 15 said the server never sends mail under a `From` a reader wrote, but the plain form has the reader's name in it. | Fixed: it says the reader's address is never in `From`, only the name beside the site's. |
| US-02's end-to-end test is in `internal/nntp`, not `internal/reader`; T-03 changed two files more than it named; T-01 falls back to `From` for a smuggled line break. | Accepted: the reports give the reasons, and each serves the story. |
| The repository has no changelog. | The epic creates `CHANGELOG.md` at its close. |

## Checks

`go vet`, and the tests of `internal/moderators`, `internal/nntp` (moderator mail), `internal/publicdocs` and `internal/handbooks`, pass on the fix branch; `make check` on the merged result.
