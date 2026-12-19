# Versions, handbooks and a welcome page: tickets

Approved by the operator on 2026-12-17, with the two proposals at the end. Derived from the approved [user stories](user-stories.md) and [ADR 0001](adr/0001-versions-of-interfaces-and-apps.md).

```mermaid
flowchart TB
  T01["T-01 Guard v1 of the interfaces"]
  T02["T-02 Apps with versions"]
  T03["T-03 Nothing secret in docs"]
  T04["T-04 Markdown becomes pages"]
  T05["T-05 The diagram as a picture"]
  T06["T-06 Serve the handbooks"]
  T07["T-07 Welcome page"]
  T08["T-08 Documentation"]
  T03 --> T06
  T04 --> T05
  T04 --> T06
  T05 --> T06
  T02 --> T07
  T06 --> T07
  T01 --> T08
  T07 --> T08
```

| Ticket | Stories | Prerequisites |
|---|---|---|
| T-01 | US-01 | none |
| T-02 | US-02 | none |
| T-03 | US-04 | none |
| T-04 | US-03, US-05 | none |
| T-05 | US-03 | T-04 |
| T-06 | US-03, US-04, US-05 | T-03, T-04, T-05 |
| T-07 | US-06 | T-02, T-06 |
| T-08 | US-07 | T-01, T-07 |

**Finished on 2026-12-17.** The [final review](code-review.md) is done and its fixes are merged (`98219cb`), `make check` is green, and the [demo](demo.md) has been run.

T-01 to T-04 can start at once, side by side.

**Shared files.** T-02, T-06 and T-07 all change `internal/management/app.go` and its tests. T-02 and T-06 do not depend on each other, but must not run at the same time: T-02 goes first. T-03 may change any page of `docs/`, and T-01 and T-02 change reference pages; conflicts there are small and solved at the merge.

## Integration

- Integration branch: `epic/web-versions-and-handbooks`, from `main` with the planning commits. Starting commit: `a7d503b` (main, 2026-12-17).
- Each ticket has its own worktree and branch, and delivers `reports/T-nn.md` with what was done, how it was checked, and what was left.

| Ticket | Status | Merge commit |
|---|---|---|
| T-01 | merged, verified (see reports/T-01.md) | `2ebdee3` |
| T-02 | merged, verified (see reports/T-02.md) | `536b78c` |
| T-03 | merged, verified; the operator decided on the doubtful findings (see docs-review.md) | `446f830` |
| T-04 | merged, verified (see reports/T-04.md) | `5de4446` |
| T-05 | merged, verified (see reports/T-05.md) | `eb3edb5` |
| T-06 | merged, verified; Safari, a screen reader and a real phone are left to the operator (see reports/T-06.md) | `3ec208c` |
| T-07 | merged, verified in Chrome; other browsers are left to the operator (see reports/T-07.md) | `9ad66ca` |
| T-08 | merged, verified (see reports/T-08.md) | `862243d` |

**Finished on 2026-12-17.** The [final review](code-review.md) is done and its fixes are merged (`98219cb`), `make check` is green, and the [demo](demo.md) has been run.

## Definition of done for every ticket

- The acceptance criteria hold, and the named evidence is in the report.
- Code is written test first, against the public interface that the ticket names.
- `make check` passes on the ticket's branch and again after the merge into the integration branch. `make web-test` too, if `web/` changed.
- `make build` needs neither npm nor the network, and no cgo.
- `make test` takes at most 2 s longer than before the epic, all tickets together.
- Reference pages change in the same commit as what they describe.

## T-01 · Guard `v1` of the interfaces

A change that breaks `v1` fails `make check`.

- A file in the repository records for `/peers/api/v1/` and `/readers/api/v1/`: each call; the fields of its request and answer with type and whether they may be missing; and each error status with its `code`, or its text form for the peers' interface.
- A test derives the same from the code and compares. Missing or different entries fail, and the message names the entry, ADR 0001, and the operator's approval. New entries fail with another message that says how to record them.
- The list of calls comes from what is really registered, so that a forgotten call is found. The types of answers are tied to the handlers, so that a handler cannot return something else unnoticed.
- `reader-api.md` and `management-api.md` say what may change within a version, and that clients must ignore unknown fields in answers.
- The rule is in the decisions of `developer/future-work.md`, and in a new `AGENTS.md` that `CLAUDE.md` includes.

**Tests.** The comparison, with small made-up records: a removed call, a renamed field, another type, a new required field and another status fail as breaks; a new call and a new optional field fail as not recorded, and pass once they are. Then the real record against the real code.

**Also in the report:** the record compared by hand with both reference pages, and any difference found.

## T-02 · Apps with versions

The apps are at `/peers/v1/` and `/readers/v1/`.

- The server has one list for each app: its versions, and which is the current one. Page and files of a version are below `/<app>/<version>/`.
- `/<app>/` and `/<app>` answer `307` to the current version, with `Cache-Control: no-cache`.
- A switch that is off gives `404` for all of it. The old `/peers/assets/…` gives `404`. The interfaces and the path of the session cookie stay.
- The builds go to `web/dist/peers/v1/` and `web/dist/readers/v1/`, and `make web` empties only the version it builds.
- `web/embed.go` says in its comment how a second version is added.
- `management-api.md` has the new paths.

**Tests.** Through the web listener, as in `app_test.go`: both apps in all combinations of the switches, redirects, old paths, headers. With two made-up versions: both served, the current one is the target. The daemon tests of subscriptions and reader visits pass unchanged.

**Also in the report:** signing in and saving a subscription in a browser, against a real daemon.

## T-03 · Nothing secret in `docs/`

`docs/` is fit to be public, and stays so.

- Every file of `docs/` is read once for secrets, real names, addresses and hosts, and anything that helps an attacker more than an operator. The result is `docs-review.md` in this epic, with a line for each file. Clear findings are fixed; doubtful ones go to the operator **before T-06 merges**.
- A test fails for: a private key; a complete Argon2 verifier; a mail address, host name or IP address that is neither reserved for documentation (RFC 2606, 5737, 3849), private, nor loopback. Exceptions are in a short list with a reason each.
- `docs/README.md` says that all of `docs/` is public on every site.

**Tests.** A planted example of each kind is found, with file and line. The allowed kinds pass. Then the real `docs/`.

## T-04 · Markdown becomes pages

A package turns one or more directories of Markdown into finished web pages, without a server.

- `docs/` is embedded in the program. A test fails if a file of it is left out.
- Input is a list of handbooks: name, title, readers, directory. Output is, for each path, the page or file with its content type.
- `handbook/05-configuration.md` becomes `/handbooks/operator/handbook/05-configuration`, and a `README.md` the address of its directory. Other files keep their names and are plain text.
- Headings get the same addresses as on GitHub, since the links in `docs/` use those.
- Links between pages are rewritten, also from one handbook to another. Links to files outside lead to `https://github.com/isotopp/gonn`.
- Each page has a title, the list of chapters with the present one marked, previous and next, and its own contents. Navigation areas are `nav` elements with an ARIA label each, and there is a link to skip to the text.
- Tables, checklists and code work without inline styles. Wide tables and code scroll by themselves, can be reached by keyboard, and have a label.
- Raw HTML in the Markdown is an error that a test reports, not text that silently disappears.
- goldmark v1.8.8 or later is vendored. Nothing else is added.

**Tests.** Small made-up handbooks: each kind of link, double headings, a table with alignment, raw HTML, a second handbook and links to it. Then the real `docs/`: every link and heading address exists, every file is reached from the start page, and no page has inline code.

**Also in the report:** the time to make all pages, and the growth of the binary. If it takes more than 100 ms, pages are made at their first request.

## T-05 · The diagram as a picture

The diagram in chapter 1 shows without JavaScript.

- It is an SVG file beside the chapter, without inline styles, readable in light and dark and at the width of a phone. Its text alternative says what the diagram says, or points to the list below it that does.
- The Mermaid source stays in the Markdown file, for reading on GitHub. A test fails if the source changes and the picture does not, and if a page has a Mermaid block without a picture.

**Tests.** The two failures above, with made-up pages. **Also in the report:** the picture in both colour schemes.

## T-06 · Serve the handbooks

The handbooks can be read at `/handbooks/` without a login.

- `/handbooks/` lists the handbooks, each with a sentence on whom it is for. `/handbooks/operator/…` has the pages of T-04. `/handbooks` and directories without their slash redirect.
- They are there whenever `web.enabled` is on, whatever the other switches say.
- They have the same strict headers as the other pages, set no cookie, and look at none. Browsers check again at each visit.
- They show no name, setting, peer or version of the site.
- One stylesheet serves the handbooks and, later, the welcome page: light and dark, phone, print, visible focus, contrast of WCAG AA.
- Unknown pages, `..`, encoded slashes and `/handbooks/reader/` answer `404`.
- `management-api.md` has the new paths.

**Tests.** Through the web listener: list, pages, files, redirects, headers, all switches off, hostile paths, and the same answer with and without a session cookie.

**Also in the report:** chapters 1, 5 and 8, `site-yaml.md` and `cli.md` in Chrome, Firefox and Safari and at the width of a phone, and one page with a screen reader. Browsers or a reader that the agent cannot use are listed for the operator.

## T-07 · Welcome page

`/` lets people choose where to go.

- It offers "Read news", "Manage your news feed, for peers of this site", and each handbook, with a sentence on whom it is for and whether it needs a login.
- An app that is off does not appear. A changed switch shows at the next visit.
- Links go to `/readers/`, `/peers/` and `/handbooks/…/`.
- It uses the stylesheet of T-06 and works without JavaScript, on a phone, by keyboard and with a screen reader.
- While there is no newsreader, its entry says so.

**Tests.** Through the web listener: the four combinations of switches, a made-up second handbook, headers and no inline code.

**Also in the report:** pictures at the widths of a desk and a phone, in both colour schemes.

## T-08 · Documentation

The handbook describes what the listener now shows to whom.

- Chapter 15 has the handbooks in its table of who can reach what, says that they cannot be switched off, and shows how a reverse proxy keeps them from the public. `examples/proxy/apache.conf` has those lines, commented out.
- Chapters 1, 5, 9, 10 and 17, `site-yaml.md`, `docs/README.md`, the top-level README and the handouts have the right paths and no longer call `/` a list of links.
- `docs/README.md` says how pages are written so that they work on the web too, and how a handbook is added.
- The web newsreader's proposal names `/readers/v1/` for its app.
- `developer/future-work.md` no longer lists this epic as next.

**Checked by** a search for the old paths, the link test of T-04, and the Apache example with a login, a post and a refused handbook, if Apache is at hand. No new tests.

## After the last ticket

The whole epic is reviewed against the stories, with `code-review.md`. `demo.md` then leads through: the welcome page with each switch, the handbooks without a login, both apps at their new paths, a break of `v1` that `make check` refuses, and a planted secret that it finds.

## Questions answered

The proposals below were approved with the tickets.

1. **Where do agents read the rule of US-01?** The repository has neither `AGENTS.md` nor `CLAUDE.md`. *Proposal: a new short `AGENTS.md` with only this rule, and a `CLAUDE.md` that includes it.* A rule only in `developer/` is easily missed.
2. **The existing peers' app and accessibility.** You asked for ARIA labels and phones everywhere. The new pages have this in their tickets. The peers' app is in [future work](../../future-work.md), since its content does not change here. *Proposal: leave it there.* It could be one more ticket after T-02.

## Notes

- **T-01 touches how the readers' interface returns its answers.** Handlers return any type today, so a test cannot know the fields. The ticket ties a type to each call. That is a small change to many places, with the existing tests as the net.
- **T-04 is the largest ticket.** Splitting off navigation or links would leave pages that no test can judge as a whole.
