# Versions, handbooks and a welcome page

Approved by the operator on 2026-12-17, with the three proposals at the end.

## Problem statement

gonn's web listener serves JSON interfaces and web apps, but somebody who comes to it finds little guidance:

- The interfaces have a version in their path, but no rule says when it changes. The apps have no version, so a new one can only replace the old one at once.
- The operators' handbook can be read only in the source tree. Somebody with a problem on a running site has to find the text that fits the installed version.
- `/` is a bare list of links to the apps.

This epic writes down and guards the rule for versions, gives the apps versions, serves the documentation as web pages without a login, and makes `/` a page where people choose where to go. A handbook for people who read news will follow later, and gets its place now.

### What is there today

| Path | Today | After this epic |
|---|---|---|
| `/` | Links to the apps that are on | Welcome page |
| `/peers/api/v1/…`, `/readers/api/v1/…` | The JSON interfaces | **Unchanged**: they already have their version |
| `/peers/`, `/readers/` | The apps | Lead to the current version |
| `/peers/v1/`, `/readers/v1/` | – | The apps |
| `/handbooks/` | – | List of the handbooks |
| `/handbooks/operator/…` | – | All of `docs/` as web pages |
| `/handbooks/reader/…` | – | Kept free for the readers' handbook |
| `/metrics` | Prometheus metrics | Unchanged |

### Decided by the operator on 2026-12-17

- The version of an app is in its path, so that two versions can run side by side.
- "Site management" on the welcome page is the existing app for peers.
- The public operators' handbook has all of `docs/`: handbook, reference, handouts and examples.
- There is no switch for the handbooks. They are there whenever `web.enabled` is on.
- A version changes only if a change is not additive, and only with the operator's approval.

## Words

| Word | Meaning |
|---|---|
| **Interface** | The JSON calls below `/peers/api/` or `/readers/api/` |
| **App** | A web page with its scripts, for peers or for readers |
| **Additive** | A change that no correct client notices; [ADR 0001](adr/0001-versions-of-interfaces-and-apps.md) has the list |
| **Handbook** | A set of web pages below `/handbooks/<name>/` |

## Out of scope

- A version 2 of anything.
- A web app for the site's operator. It would need a login for operators over HTTPS; today only the control socket can manage a site.
- The text of the readers' handbook, and the newsreader itself ([its epic](../2026-12-16-web-newsreader/user-stories.md)).
- Full-text search in the handbooks, translations, and versions of a handbook: it always describes the gonn that serves it.
- Handbook pages that an operator adds or changes on their own site.
- The JSON output of `gonn` commands and the control socket.

## Definition of done

- Each story's criteria hold in a running daemon, and the evidence it names is recorded.
- Code is written test first. `make check` and `make web-test` pass on the merged result, and `web/dist` is rebuilt and committed if an app changed.
- `make build` still needs neither npm nor the network, and no cgo.
- The content security policy stays as strict as it is: nothing from other hosts, no inline scripts or styles.
- The reference and the handbook change in the same commit as what they describe.

## US-01 · The rule for versions is written down and guarded

As the author of a client, I can rely on `v1` to stay as it is. As the operator, I decide when it does not.

- The reference pages of both interfaces say what can change within a version and what a client must tolerate, as in [ADR 0001](adr/0001-versions-of-interfaces-and-apps.md).
- The repository has a record of what `v1` of both interfaces promises: the calls, the fields of requests and answers with their types, and the error codes with their status.
- `make check` fails if the code no longer keeps a promise in the record. The message names the difference and says that this needs a new version and the operator's approval.
- An addition passes once it is entered in the record.
- The instructions for people and agents who work on gonn name the rule.

**Completion evidence.** Tests of the comparison: a removed call, a renamed field, another type, a new required field, and another status each fail; a new call and a new optional field pass once recorded. The record is compared with both reference pages by hand, once.

## US-02 · The apps have a version in their path

As the operator, I can offer a new version of an app while the old one still works.

- The apps are at `/peers/v1/` and `/readers/v1/`, with their files below that.
- `/peers/`, `/peers`, `/readers/` and `/readers` lead to the current version with a temporary redirect, so that browsers do not remember it.
- The interfaces stay at their paths. Logins and sessions work as before, and a session holds in every version of the newsreader.
- `web.peers` and `web.readers` switch an app with all its versions and its interface. What is off answers `404`.
- The paths of the files before this epic answer `404`. There is no installed base.
- A further version needs a build of its own and one more entry in the list of versions, and no other change to the server.

**Completion evidence.** Tests with two made-up versions of an app: both are served, the redirect leads to the current one, and the switch turns off both. The daemon tests for subscriptions and reader visits pass. Signing in to the peers' app and saving a subscription works in a browser.

## US-03 · Read the operators' handbook on the site

As an operator, I can read the documentation of exactly the gonn I run, in a browser, without a login.

- `/handbooks/operator/` shows the start page of the documentation. All pages of `docs/` are below it: handbook, reference, handouts and examples.
- The pages always belong to the running program. A changed page in `docs/` cannot be forgotten in a build, or `make check` fails.
- Each page has a title, the list of chapters, links to the previous and next chapter, and its own contents. Each heading has an address of its own.
- All links between pages work, also those to a heading. Links to files outside `docs/`, such as `developer/`, lead to the public source, or the text does without them.
- Tables, code, checklists and the diagram in chapter 1 look right. Example files are shown as plain text and can be downloaded as they are.
- Pages can be read on a phone, in print, with light and dark colours, with a keyboard and a screen reader, and without JavaScript.
- They never ask for a login, set no cookie, and show nothing of the site: no name, setting, peer or version number.
- The Markdown files stay the only source and still read well in the source tree.

**Completion evidence.** A test follows every link from the start page: no `404`, no missing heading, every file of `docs/` reached. Tests that the answers are the same with and without a login and contain no site data. Chapters 1, 5 and 8 and two reference pages looked at in Firefox, Chrome and Safari, and at the width of a phone.

## US-04 · Nothing secret gets published

As the operator, I can be sure that the public pages hold no secrets, now and after every change.

- All of `docs/` is read once with this question, and findings are removed before the pages are served. The result is written down in this epic.
- `make check` fails if `docs/` contains a private key, a complete password verifier, or a mail address, host name or IP address that is not reserved for documentation, private or on a short list of known exceptions.
- `docs/README.md` says that everything in `docs/` is public on every site.
- Only `docs/` is served. Nothing from `developer/` or the site directory can be reached, whatever the path.

**Completion evidence.** The written review. Tests that the check finds a planted example of each kind, and that paths with `..`, encoded slashes and unknown names answer `404`.

## US-05 · Room for more handbooks

As the operator, I can later add a handbook for readers without moving the first one.

- `/handbooks/` lists the handbooks with a sentence on whom each is for. Today that is one.
- A further handbook needs a directory of Markdown files and one entry in a list: name, title, readers and directory. Navigation, links, looks and the checks of US-03 and US-04 then apply to it.
- Links from one handbook to another work and are checked.
- `/handbooks/reader/` answers `404` until that handbook exists, and nothing links to it.

**Completion evidence.** Tests with a second, made-up handbook: it is listed and served, a link between the two works, and a broken one is found.

## US-06 · A welcome page to choose from

As somebody who comes to the site's address, I see at once where to go.

- `/` offers: **read news** (the newsreader), **manage your news feed** (the app for peers of this site), and **handbooks**. Each has a sentence that says whom it is for and whether it needs a login.
- An app that is switched off does not appear. The handbooks always do.
- With several handbooks, each can be chosen directly.
- Links go to `/readers/` and `/peers/`, so they stay good when a version changes.
- The page works without JavaScript, on a phone, with a keyboard and a screen reader, in light and dark colours. It looks like the handbooks.
- A changed switch shows at the next visit, without a restart.

**Completion evidence.** Tests for each combination of the two switches. A look in three browsers and at the width of a phone.

## US-07 · The documentation says so

As an operator, I know what my web listener shows to whom.

- The reference lists the new paths, and that the handbooks need no login and have no switch of their own.
- The security chapter names the handbooks in its table of who can reach what. It says how to keep them from the public with a reverse proxy.
- The chapters on configuration and troubleshooting, the handouts and the example for Apache have the new paths. The example still leaves `/readers/` out of the log.
- The epic of the web newsreader names the new path of its app.

**Completion evidence.** A search for the old paths finds nothing outdated. The example for Apache is tried with the new paths, including the login of a reader.

## Questions answered

The proposals below were approved with the stories.

1. **How do the Markdown files become web pages?** *Proposal: gonn does it itself at start, with the Go library [goldmark](https://github.com/yuin/goldmark) as a new vendored dependency.* It is pure Go. The pages can then never be older than `docs/`, and a change to the handbook needs no npm. The other way is to build them with npm and commit the result, as for the apps. That needs no Go dependency, but every change to the handbook would also change generated files, and parallel branches would conflict in them.
2. **May the pages show gonn's version number?** *Proposal: no.* They are public, and the number would tell strangers which known faults to try. `gonn version` tells the operator.
3. **Which name for "site management"?** *Proposal: "Manage your news feed, for peers of this site".* "Site management" would lead the site's own operator to a page where their login does not work.

## Notes

- **The interfaces need no new paths.** You asked for `/v1` where it is missing. It is missing only at the apps and at `/metrics`, where Prometheus expects the path without one. What was missing is the rule, so US-01 is about that.
- **No secrets found so far.** A search of `docs/` on 2026-12-17 for keys, verifiers, addresses, names and passwords found only examples and placeholders. It is no substitute for the reading in US-04.
- **Always on means public.** A site whose listener can be reached from the internet now tells everyone that it runs gonn, with the full operators' handbook. Until now `/` says so too, but in one word.
- **The readers' handouts** in `docs/handouts/readers/` have blanks for the operator to fill in. They are a good start for the readers' handbook, but not that handbook.
- **Order with other epics.** This one should come before the newsreader app is built, which then starts at its final path. The container image does not depend on it.
- **Order within this epic.** US-01 and US-02 are independent of the handbooks. US-04's reading comes before US-03 is merged, US-05 shapes US-03 from the start, and US-06 and US-07 come last.
