# Web newsreader: tickets

Derived from the approved [user stories](user-stories.md). On 2026-12-17 the operator approved the [prototype](prototype.md#decisions) and ordered the build.

T-01 to T-09 are the first half, US-02 to US-08: a newsreader for daily use at a desk. At the stop that the stories ask for, the operator tried it on 2026-12-17, before the fixes of the [code review](code-review.md), found it useful, and ordered the second half without changes to the stories. Fine tuning comes later. T-10 to T-16 are the second half, US-09 to US-15. The operator asked to go ahead, so these tickets were not shown before the work.

```mermaid
flowchart TB
  T01["T-01 Frame, login, theme"] --> T02["T-02 Groups"]
  T02 --> T03["T-03 The menu"]
  T03 --> T04["T-04 Space goes on"]
  T04 --> T05["T-05 Reading"]
  T05 --> T06["T-06 Undo"]
  T06 --> T07["T-07 Keys and screen readers"]
  T07 --> T08["T-08 No waiting"]
  T08 --> T09["T-09 Documentation and demo"]
  T09 --> T10["T-10 Phone, mouse, looks"]
  T10 --> T11["T-11 Keep for later"]
  T11 --> T12["T-12 Rules"]
  T12 --> T13["T-13 Find"]
  T13 --> T14["T-14 After a holiday"]
  T14 --> T15["T-15 Write"]
  T15 --> T16["T-16 Learn it, documentation, demo"]

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03,T04,T05,T06,T07,T08,T09,T10,T11,T12,T13,T14,T15,T16 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Commit |
|---|---|---|---|
| 🟢 [T-01: Frame, login and theme](#t-01) | US-02 | none | `2c1ac6b` |
| 🟢 [T-02: Groups](#t-02) | US-02 | [T-01](#t-01) | `cd1fe1c` |
| 🟢 [T-03: The menu](#t-03) | US-03 | [T-02](#t-02) | `3e4e433` |
| 🟢 [T-04: Space goes on](#t-04) | US-04 | [T-03](#t-03) | `87a76f3` |
| 🟢 [T-05: Reading](#t-05) | US-05 | [T-04](#t-04) | `da3213f` |
| 🟢 [T-06: Undo](#t-06) | US-06 | [T-05](#t-05) | `e772c70` |
| 🟢 [T-07: Keys and screen readers](#t-07) | US-07 | [T-06](#t-06) | `a65e706` |
| 🟢 [T-08: No waiting](#t-08) | US-08 | [T-07](#t-07) | `5bf52b8` |
| 🟢 [T-09: Documentation and demo](#t-09) | all | [T-08](#t-08) | `350dc77` |
| 🟢 [T-10: Phone, mouse and looks](#t-10) | US-09 | [T-09](#t-09) | `d39955f` |
| 🟢 [T-11: Keep for later](#t-11) | US-10 | [T-10](#t-10) | `e286885` |
| 🟢 [T-12: Rules](#t-12) | US-11 | [T-11](#t-11) | `c4b8e1d` |
| 🟢 [T-13: Find](#t-13) | US-12 | [T-12](#t-12) | `a6de428` |
| 🟢 [T-14: After a holiday](#t-14) | US-13 | [T-13](#t-13) | `cb602f2` |
| 🟢 [T-15: Write](#t-15) | US-14 | [T-14](#t-14) | `9c1d88b` |
| 🟢 [T-16: Learn it, documentation and demo](#t-16) | US-15 | [T-15](#t-15) | `7a1b1ee` |

## Integration

- Branch `epic/web-newsreader`, started from `9f2969a` (`origin/main`, 2026-12-17).
- Merged into `main` as `828f90c` and released as v0.4.0 on 2026-12-17. The release workflow passed, and `0.4.0`, `0.4` and `latest` name the same image.
- All tickets change the same app, so one agent works on them in order, on this branch. Each ticket is at least one commit of its own with `make web-test` green. This file is updated with each.

## For every ticket

The stories' definition of done holds. In addition:

**Logic apart from the page.** States, pages, labels, keys, marks and undo are plain TypeScript without Preact and DOM. Their tests are written first. Views only show a state and pass on events.

**The interface is fixed.** The app uses `/readers/api/v1/` as [documented](../../../docs/reference/reader-api.md). It ignores unknown fields. The tests use the examples in `internal/readerapi/testdata/`, not copies of them. If something is missing in the interface, write it down here and work without it.

**ARIA** (operator, 2026-12-17).

- The element that says what it is comes first (`button`, `nav`, `main`, `dialog`), then ARIA for what HTML cannot say.
- Each region of the page, each control and each list has a name, from its visible text or with `aria-label`. A button with only an icon always has one.
- States are announced, not only coloured: selected, partly selected, opened, current, busy. Messages go to a live region that stays in the page.
- After a change of the screen the focus is in a sensible place, and it is never lost when a list is drawn again.

**Ready for themes** (operator, 2026-12-17).

- Each screen, region and repeated thing has a class that says what it is (`thread`, `thread-subject`, `article-quote`), and what there is only once also has an id. States have a class of their own or an ARIA attribute to select by.
- Style rules select by class, not by id, element order or depth, so that a theme can override them.
- All colours, fonts, sizes of text, distances and radii are custom properties in one file. No other file has a literal colour. Light and dark are two sets of values.
- No style in the markup or from scripts. A value that must be computed is set as a custom property.
- `web/readers/THEMING.md` lists the custom properties, and the ids and classes that a theme may rely on. A test finds one that is listed and gone.
- A switch for themes is not part of this.

<a id="t-01"></a>

### T-01: Frame, login and theme

- Preact is added to the build with exact versions and the lock file. `make build` needs no npm as before.
- The client of the interface has types for the calls and errors of US-02 to US-08, tested against gonn's examples. It handles `no_session`, `429` and `503` with `Retry-After`, and no connection.
- Login, logout, and the way back to the same place after a session has ended. The message of the day appears once, until it changes.
- The address shows the place (groups, a group), so that reload, back and bookmarks work without a change to the server.
- The style files and `THEMING.md` as above, with the looks of the prototype in light and dark.

**Done when** the tests cover each error of a login and the way back, and a login and reload work in a browser against a real gonn.

<a id="t-02"></a>

### T-02: Groups

- The subscribed groups in the user's order with unread counts; the list of all groups with a filter by name and description; subscribe and unsubscribe with a key or a click; order by dragging and by keys.
- A first visit without groups leads to the list of all groups.
- `409 changed` is solved by applying the change to the new list.

**Done when** filter, order and the conflict are tested, and a first visit on a fresh account works.

<a id="t-03"></a>

### T-03: The menu

- US-03 complete: pages that fit and stay, labels, selecting by label, click and range, opening threads, single articles, partly selected threads, looking at an article without leaving.

**Done when** labels, pages of different heights, toggling and partly selected threads are tested, and nothing moves when articles arrive.

<a id="t-04"></a>

### T-04: Space goes on

- US-04 complete for the menu and groups, with the button that says what comes next, `X`, `Z`, `N`, `P`, `G` and Enter. `Z` and the steps within articles are finished in T-05.
- Marks are sent as US-04 says. Articles hidden by rules are finished with the group, as the reference describes.
- The setting for passed-over articles is kept in the user's settings.

**Done when** the flow is tested as a sequence of keys with the marks that are sent.

<a id="t-05"></a>

### T-05: Reading

- US-05 complete, and what T-04 left. Text from strangers is only ever shown as text, with the direction of writing isolated.
- At most 4 requests for attachments at once, as the reference asks.

**Done when** the order of articles and each key are tested, the nine keys of the research example lead through a group, and hostile article text does nothing in a browser.

<a id="t-06"></a>

### T-06: Undo

- US-06 complete: the last ten actions, also from the next group, with the message and `Ctrl`/`Cmd`+`Z`.

**Done when** undo after a page, a group, a thread and an unsubscription is tested, with the marks that are sent.

<a id="t-07"></a>

### T-07: Keys and screen readers

- US-07 complete: help with `?`, Caps Lock, layouts, text fields, the browser's own shortcuts, and the setting without single-letter keys.
- The whole app is checked against "ARIA" above, also the earlier tickets.

**Done when** US, German, French and Russian keyboards and Caps Lock are tested. The accessibility tree of each screen is in the report. A visit with a real screen reader is awaiting the operator if none can be run.

<a id="t-08"></a>

### T-08: No waiting

- US-08 complete: loading ahead, reading without a connection, marks that wait, marks sent when the page closes.

**Done when** a slow, a broken and a returning connection are tested, and a measurement with 100 ms of delay is in the report.

<a id="t-09"></a>

### T-09: Documentation and demo

- The pages that say the newsreader is still to be written say what it can do, and that posting, rules and phones follow: the welcome page, `docs/README.md`, chapter 10, the reader API reference, `management-api.md` and the handout for readers.
- `web/dist` is built, and a test or check finds nothing left of the placeholder.
- `demo.md` leads the operator from an empty site to a visit, and was run.

**Done when** `make check` and `make web-test` pass on the branch, and the demo was run as written.

<a id="t-10"></a>

### T-10: Phone, mouse and looks

- US-09 complete: every screen so far from 360 pixels of width upwards, without scrolling sideways. On a phone there are no labels, rows are at least 44 pixels high, and the button for "go on" is at the bottom within reach of the thumb, clear of the phone's own bars.
- A menu for each row, with its button and with a right click, has what applies to a thread: select, open, mark read. Later tickets add to it. It works by keyboard.
- Light and dark always follow the system, also when it changes while the page is open (operator, 2026-12-17). There is no switch for it in the app.
- Text size follows the browser, also at 200 %. A setting shows articles in the fixed-width typeface.
- Later tickets keep all this for what they add.

**Done when** a test computes the contrast of the colours in both modes (WCAG AA), and screenshots at 390 pixels and in the iOS simulator, if one can be run, are in the epic.

<a id="t-11"></a>

### T-11: Keep for later

- US-10 complete: `l` while reading, `L` and labels in the menu, the sign in the menu, and one list over all groups with its place in the address.
- Finishing a group, `X`, and marking all read leave these articles alone. Undo covers keeping and releasing.

**Done when** tests show which marks are sent, and two logins of one user show the same.

<a id="t-12"></a>

### T-12: Rules

- US-11 complete: `K` with its choices and its default, the look of what a rule selected, the number of hidden threads and showing them, the name of the rule on each thread, and the list of all rules with changing and deleting.
- After a rule is made, the menu follows it at once without moving other rows on the page. Making and deleting a rule can be undone.

**Done when** the dialogue and its default are tested, and a visit with only Space reads the selected threads and nothing else.

<a id="t-13"></a>

### T-13: Find

- US-12 complete: `/` filters the menu by subject and author, without regard to accents and case. The result has labels, and all matches can be selected. Escape restores page and selection.
- Space in a result never marks what the filter left out.
- `G` finds groups by parts of their name, as it does already; check it against the story.

**Done when** accents, case, no match and the marks after a filter are tested, and the time to filter 5,000 articles is in the report.

<a id="t-14"></a>

### T-14: After a holiday

- US-13 complete: the question before a menu with more than 500 unread articles, and the screen with one decision for each group. Nothing is sent before the user confirms.
- Every choice can be undone, also the screen for all groups as one action.

**Done when** each choice is tested with the marks that it sends, and its undo.

<a id="t-15"></a>

### T-15: Write

- US-14 complete: follow up, new thread, name and address before the first post, the groups and the warning, refusals, moderated groups, mail to the author, and cancelling own articles.
- What others see is said truthfully: check it against what gonn puts into the headers.
- A draft survives an error, a reload and a new login of the same user. Another user of the same browser never sees it. It is gone after posting and after logout, and the app asks before a logout that would lose one.
- A lost answer never makes two posts: the same `key` is sent again, as the reference describes.

**Done when** the tests cover errors, reload, change of user and a lost answer, and a post made here is read over NNTP from a real gonn, and an answer sent over NNTP is read here. tin, if it is installed.

<a id="t-16"></a>

### T-16: Learn it, documentation and demo

- US-15 complete: three short steps on the real menu in the first visit, which can be skipped and seen again from the help; the handout for readers; chapter 10.
- The documentation no longer says that posting, rules and phones follow. The draft of the handbook for readers is on another branch and is not part of this.
- `THEMING.md` covers all that is new, and `demo.md` the second half, run as written.

**Done when** `make check` and `make web-test` pass on the branch, and the demo was run. The trial with a person waits for the operator.

## Not checked by the builder

Safari, Firefox, a real screen reader and real phones need the operator, unless a ticket's report says otherwise.
