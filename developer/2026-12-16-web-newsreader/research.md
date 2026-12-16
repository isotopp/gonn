# Web newsreader: research on nn's user interface

Research of 2026-12-16, before planning. Apart from the scope for [MIME](#mime), nothing here is approved yet; the [open questions](#open-questions) are for the operator. What the newsreader needs from the server is in [`gonn-demands.md`](gonn-demands.md).

## Goal

A modern newsreader in the browser for end users. gonn serves the TypeScript app, and the app reads over NNRP from gonn or another news server. It takes over the flow and the keyboard control of nn, so that a reader gets through a lot of news quickly. It also works with the mouse, has a proper search, and looks like a current web app.

We take nn's ideas, not its code or its looks. nn appears to be abandoned: its [homepage](https://www.nndev.org/) offers 6.7.5 and a beta of 6.8 whose only new feature is an experimental command for MIME. This text describes behaviour from the manual. Nobody needs to open nn's source to build the app.

## Summary

1. **nn is fast because it separates deciding from reading.** You decide on a whole page of subjects at once, one keystroke per interesting thread, and nothing for the rest. Only then do you read.
2. **One key does the default thing everywhere.** Space goes to the next menu page, then to the selected articles, then to the next group. Pressing only Space is a valid way to read news: it shows what was auto-selected and marks the rest as read.
3. **The menu is a fixed page, not a scrolling list.** The letters in front of the rows only work because the rows do not move. This is the most important thing to keep, and the one a modern web app would get wrong by habit.
4. **Passing over an article is a decision.** What you saw and did not select is marked read when you leave the group. This keeps the backlog at zero. It also needs a good undo; nn offers only ways to mark articles unread again by hand.
5. **The pause between the phases is free loading time.** While the reader is still selecting, the app already knows which articles come next and can fetch them. Reading then never waits for the network.
6. **A browser cannot speak NNTP by itself.** It has no TCP sockets. gonn has to carry NNTP over a WebSocket, also towards other news servers. This is the largest demand on gonn.
7. **Articles are plain or MIME, and the app decodes both.** RFC 5536 makes MIME part of the article format. gonn has to do nothing for it. Binary newsgroups are out of scope.
8. **NNTP has no place for read marks and no full-text search.** Both need a decision about gonn.

## How nn works

Source: the manual [nn(1) of release 6.7.3](https://manpages.debian.org/wheezy/nn/nn.1.en.html). Section names are in parentheses.

### The four ideas, checked

| Idea | What the manual says |
|---|---|
| Space goes forward through the news, and you read only auto-selected articles | Correct. Articles you selected by hand are read too, of course. Space also marks the unselected articles of the page as *seen*, which by default become *read* when you leave the group. |
| Selecting and reading are two phases for each group | Correct. There are two exceptions: *preview* (`%`) shows one article from the menu, and `Z` reads the selection so far and then returns to the menu. |
| Lower-case letters and digits select a collapsed thread; after the selection you read, then comes the next group | Correct, but **collapsing is off by default** (`consolidated-menu`). As delivered, nn has one row per article, sorted by subject, with a repeated subject shown only as `>`. nn's "thread" is a set of articles with the same subject, not a tree of references. |
| Upper-case letters do other things | Correct for the menu, where punctuation has commands too. In the reading phase lower-case letters are commands as well, since there is nothing to select: `n` next, `k` skip subject, `l` leave for later. |

### The flow

```mermaid
stateDiagram-v2
    state "Selection: menu page" as Menu
    state "Reading: selected articles" as Read
    [*] --> Menu: first group with unread articles
    Menu --> Menu: letter or digit (toggle a row)
    Menu --> Menu: Space, more pages (page becomes seen)
    Menu --> Read: Space on the last page, something selected
    Menu --> NextGroup: Space on the last page, nothing selected
    Menu --> Read: X (all pages become seen)
    Menu --> Read: Z (then back to this menu)
    Menu --> NextGroup: N (marks nothing more)
    Read --> Read: Space (next text page, then next article)
    Read --> Menu: = (back to the menu)
    Read --> NextGroup: Space after the last article
    state "Next group with unread articles" as NextGroup
    NextGroup --> Menu
    NextGroup --> [*]: no group left
```

What this costs: take a group with 120 new threads, 30 on a page, of which you want five. That is five letters and four Spaces, nine keystrokes to deal with the whole group before reading. A mail-like reader needs one step for each of the 120 rows, or careful use of the mouse.

### The menu

(*Selection mode*, *Consolidated menus*)

- One page of rows. Each row starts with its label, `a` to `z`, then `0` to `9`, so at most 36 rows have one.
- A row shows the sender (shortened to 16 characters), the number of lines, and the subject. A collapsed thread shows a count: `[4]`, or `[2/3:5]` for two selected of three unread of five in all.
- A label toggles: the same key again deselects. On a collapsed thread it selects all its unread articles.
- The cursor moves to the row after the one just changed, for the commands that work on the current row: `.` toggles it, `*` takes everything with its subject, `-x` a range up to `x`.
- `=` selects by a regular expression over all pages. `(x` opens a collapsed thread, `)x` closes it.
- Nothing needs Enter, and only risky commands ask for a `y`.

### The states of an article

(*Article attributes*)

| State | Meaning | On leaving the group |
|---|---|---|
| unread | Not shown yet | Stays unread |
| seen | Was on a menu page that you left with Space or `X` | Becomes read (`auto-junk-seen`, on by default) |
| selected | Chosen by hand | Stays selected for the next visit |
| auto-selected | Chosen by a rule | Becomes unread; the rule will choose it again |
| leave (`l`) | Offered once more at the end of this group's reading | Becomes *leave-next* if you decline |
| leave-next (`L`) | Kept until you read it or change it | Stays |
| read | Was read or saved | Is read |
| killed | Removed by a rule, not shown | Is read |

Two details matter. Enter does the same as Space but does not mark the page as seen. And quitting in the middle loses nothing: neither unread articles nor selections.

### Rules: kill and auto-select

(*Automatic kill and selection*)

`K` opens a short dialogue: kill or select; by subject or by name; this group or all; for how many days. **Pressing Enter at once kills the subject in this group for 30 days.** The default is the common case, and it expires, so the list of rules does not grow for ever. Rules can also match a regular expression, only follow-ups, or only first articles, and `~` turns a group into "only what I selected".

### Order of the groups

(*Group presentation sequence*, *Merging news groups*)

The reader does not choose a group each time. nn walks through a sequence the user wrote once, and skips groups without news. Groups can be merged into one menu. `G` jumps to a group, `N` and `P` go on and back, `U` unsubscribes, `Y` gives an overview. For somebody back from a holiday there is a catch-up mode that asks one question per group, and `limit` shows only the newest articles.

### Why it works

| Principle | Effect |
|---|---|
| Decide in bulk | The eye reads 30 subjects at a glance; the hand acts only on the few good ones |
| No cost for "no" | Uninteresting threads take no keystroke at all |
| One default key | No thought about what comes next |
| Direct addressing | A label selects a row at once, without moving a cursor there. Browser extensions with link hints use the same trick today. |
| Stable page | You can press letters while still reading the page |
| Uninterrupted reading | After the decision there is only text, no list that tempts you away |
| Zero backlog | Leaving a group finishes it |

### What has aged

- Grouping by subject: it joins unrelated threads with the same subject, and splits a thread whose subject changed.
- No real undo for "marked as read", though the default marks a lot: you go back with `P` or use `:unread`, and choose again.
- Case as the only mark between selecting and commanding: with Caps Lock on, a letter does something else.
- Tens of variables to repair the defaults, and submenus such as `J` pressed up to four times.
- No MIME (the [app needs it](#mime)), no search in the text of articles, marks only on one machine.
- Shell escapes, unpacking of archives, folders, macros, layouts: not our task.

## Other readers

- **Gnus** has a [pick mode](https://www.gnu.org/software/emacs/manual/html_node/gnus/Pick-and-Read.html) for the same two phases. Its manual names nn as the model. Space pages through the list and starts reading at the end. It works on real threads, which shows that the flow does not depend on grouping by subject.
- **Web gateways** exist, such as [go-pugleaf](https://github.com/go-while/go-pugleaf), a server with a web interface for browsing and posting. A short search found no web reader with nn's flow. It was not exhaustive.

## Design for the web

### Keep, change, drop

| nn | Web app |
|---|---|
| Two phases for each group | **Keep.** It is the product. |
| Space as the one way forward | **Keep**, with a large button that says what Space does next: "Next page", "Read 5 threads", "Next group: comp.lang.go" |
| Labels `a`–`z`, `0`–`9` on a fixed page | **Keep.** Pages, no endless scrolling. The number of rows follows the window, 36 at most. |
| Upper-case commands | **Keep** the letters where they still make sense |
| Seen becomes read | **Keep**, and add undo |
| `K` with a good default that expires | **Keep** as a small dialogue; `K` `Enter` is the default |
| Group sequence | **Keep** as an ordered list of subscriptions, sorted by dragging or keys |
| Grouping by subject | **Change** to threads by `References`, with the subject for articles whose references are missing |
| Collapsing as an option | **Change**: always collapsed; opening a thread is the exception |
| Eight states | **Change** to five: unread, selected, later, read, killed. *Seen* is kept only inside the group visit. |
| `J` submenus, `=` regular expressions | **Change** to search and a command palette |
| Marks on one machine | **Change**: the same on every device, see [read marks](#read-marks-and-settings) |
| Shell, folders, unpacking, macros, layouts, printing | **Drop** |

### The two screens

Selection. A narrow list of groups on the left can be hidden; on a phone it is.

```text
┌────────────────┬───────────────────────────────────────────────────────────┐
│ GROUPS         │ comp.lang.go               87 threads · 214 new · page 2/4 │
│                │                                                  [Search /]│
│ local.general ✓│  a   Generics and method sets      [12]  M. Example   09:12│
│▸comp.lang.go 87│ ▐b▌★ Go 1.28 release candidate      [4]  R. Sample    08:55│
│ comp.unix    41│  c   Re: cgo on macOS               [2]  T. Person   Tue   │
│ news.software 9│ ▐d▌  Profiling allocations          [7]  A. Writer   Tue   │
│ sci.space    63│  e ◷ Module proxies                 [1]  K. Author   Mon   │
│                │  …                                                         │
├────────────────┴───────────────────────────────────────────────────────────┤
│ 5 selected (11 articles) · 3 hidden by rules       [ Next page ␣ ]  [ ? ]  │
└────────────────────────────────────────────────────────────────────────────┘
```

`▐b▌` is selected, `★` says a rule did it, `◷` is kept for later. Selection must also show in a shape or sign, not only in a colour.

Reading. The list is gone. One article after the other, in thread order, with the position always visible.

```text
┌────────────────────────────────────────────────────────────────────────────┐
│ ← Menu (=)     comp.lang.go     thread 2 of 5 · article 3 of 11 ▓▓▓░░░░░░░ │
│                                                                            │
│   Go 1.28 release candidate                                                │
│   R. Sample · Wed 08:55 · in reply to M. Example                           │
│   ▸ 14 quoted lines                                                        │
│   I tried it on two of our services …                                      │
├────────────────────────────────────────────────────────────────────────────┤
│ skip thread k · later l · follow up F              [ Next article ␣ ]      │
└────────────────────────────────────────────────────────────────────────────┘
```

### Keys

Proposal. The letters follow nn where nothing speaks against it.

| Key | In the menu | While reading |
|---|---|---|
| `Space` | Next page, then read, then next group; the page becomes seen | Next screen of text, then next article, then next group |
| `Shift`+`Space` | Previous page | Previous screen of text |
| `Enter` | As Space, but the page stays unread | One line down |
| `a`–`z`, `0`–`9` | Toggle the thread | – |
| `n` / `p` | (labels) | Next / previous article |
| `k` | (label) | Skip the rest of this thread, mark it read |
| `l` | (label) | Keep the article for later, go on |
| `*` | Toggle everything in the current thread | Also read the rest of this thread |
| `↑` `↓`, `.` | Move the cursor; toggle the row | `↑` `↓` scroll |
| `→` `←` | Open or close the thread; `→` on an article previews it | – |
| `PageUp` `PageDown` | Other pages, marking nothing | Scroll |
| `=`, `Escape` | – | Back to the menu |
| `Z` | Read the selection now, then come back | Back to the menu |
| `X` | Mark all pages seen, read the selection | Mark the group read, next group (asks first) |
| `N` / `P` | Next / previous group, marking nothing more | The same |
| `K` | Rule for a thread or an author | The same, for this article |
| `L` | Keep threads for later | Keep the article for later |
| `G` | Go to a group: type a part of its name | The same |
| `U` | Unsubscribe, with undo | The same |
| `F` / `R` | – | Follow up in the group / reply by mail |
| `/` | Search | Search |
| `?` | Keys of this screen | Keys of this screen |
| `Ctrl`/`Cmd`+`Z` | Undo the last marking | The same |

Differences from nn: in nn's menu `/` moves the cursor up and `=` searches; on the web `/` is the usual key for search. `%` for preview becomes `→`.

### Problems of keys in a browser

- **Caps Lock turns a selection into a command.** `X` instead of `x` would mark a whole group. The app should read the state of Caps Lock and Shift from the key event, treat the key by Shift alone, and show a hint.
- **Keyboard layouts.** Use the character (`event.key`), not the position, so that a German or French keyboard finds the printed letters. Take the position (`event.code`) only for labels on layouts without Latin letters. nn's `~` and `^` are dead keys on many keyboards, so they are not used above. Every command with punctuation also needs a button or an entry in the command palette.
- **A held key.** Space held down may scroll an article, but must not run on into the next article or group. Ignore repeated key events at these borders.
- **Focus.** In a text field all letters are text. Space on a focused button presses it, so after a mouse click the focus has to go back to the menu or the article.
- **Browser shortcuts.** Apart from undo, take no combination with `Ctrl`, `Cmd` or `Alt`.
- **Accessibility.** [WCAG 2.1, criterion 2.1.4](https://www.w3.org/WAI/WCAG21/Understanding/character-key-shortcuts) (level A) requires that shortcuts of single characters can be turned off or remapped, or work only with focus on their component. The criterion covers labels and upper-case letters too. So the app needs a setting to turn them off, and must be usable in full without them. Screen readers use single letters themselves; test with one early.

### Mouse and touch

| Action | Effect |
|---|---|
| Click or tap on a row or its label | Toggle the thread, as the letter does |
| Shift-click | Select a range |
| Click on the count `[12]` | Open the thread |
| A small preview button on the row, also on hover | Preview |
| The large button at the bottom | What Space does |
| Right click or the menu button of a row | Later, rule for the thread, rule for the author |

A click selects and does not open the article. That differs from a mail program, and is the point of the flow, but new users will stumble over it. The large button and a short introduction on the first visit have to teach it. On a phone, the labels give way to large rows, and the button sits under the thumb.

### Threads

- Build threads in the browser from the overview, which has `Subject`, `Date`, `Message-ID` and `References`.
- Use `References` first. Join articles without usable references by their base subject, as the `REFERENCES` algorithm in [RFC 5256](https://www.rfc-editor.org/rfc/rfc5256.txt) does.
- A row stands for the **unread** articles of a thread. Selecting it selects those. Older articles of the thread can be shown while reading.
- If a subject changes inside a thread, show the new subject when the thread is opened.

### Rules

- Two effects, *select* and *hide*, on a thread, a subject or an author, for a group or everywhere, with an end date. 30 days is the default, as in nn.
- A rule for a thread should use the Message-ID of its first article and look for it in `References`. That is exact, where nn could only compare subjects. A server may trim long `References`, so keep the subject as a second way.
- Replies to your own articles are always selected. nn has this as an option (`auto-select-rw`).
- The menu says how many threads the rules hid, and shows them on request. A rule that hides too much must be visible.
- The app shows why a thread was selected or hidden, and the rule can be changed there.

### Undo, and a frozen page

- When Space marks a page or a group, a message says so for some seconds: "142 articles marked read · Undo". Undo also works after going on to the next group.
- Fix the list of a group on entry. Articles that arrive meanwhile appear as "6 new" and join the list only on request, never by themselves: a row that moves under the finger selects the wrong thread.
- If the window changes size, keep the labels of the page until the next page.

### Search

| Kind | How | Needs from gonn |
|---|---|---|
| In the current group: subject, author | In the browser, over the overview that is already loaded | Nothing |
| Select by search: "select all 14 matches" | The same; replaces nn's `=` | Nothing |
| Groups by name and description | In the browser, over `LIST ACTIVE` and `LIST NEWSGROUPS` | Nothing |
| A header over a whole group | `HDR` or `OVER`, then filter in the browser | Nothing |
| Full text, and over many groups | An index on the server | [G-07](gonn-demands.md#g-07--full-text-search) |

NNTP has no standard command for full-text search, and gonn has no `XPAT`. The app should therefore treat full-text search as an extra of gonn. With another server, it offers the other kinds and says so. Search results are again a menu with labels: the same selection, the same reading.

### Coming back after a long time

A group with thousands of new articles needs more than a menu of 80 pages. Offer on entry: everything, only the newest N or the last days, or only what the rules select. The rest is marked read, with undo. Catching up over all groups is one list with one decision per group.

## Technical findings

### Getting NNTP into the browser

A web page cannot open TCP connections. Chrome's [Direct Sockets](https://developer.chrome.com/docs/iwa/direct-sockets) exist only for isolated web apps, which users would have to install. The choices:

| Way | For | Against |
|---|---|---|
| **A. NNTP over a WebSocket.** gonn passes the bytes on; the app speaks NNTP. | The app is a true NNRP client and works with any server behind such a tunnel. gonn's reader service, its accounts and its limits stay the only way to articles. Small on gonn's side. | The app needs an NNTP and MIME parser in TypeScript |
| **B. A JSON interface.** gonn speaks NNTP or reads its stores, the app gets JSON. | Simple app; the server can thread and filter | A second reader interface beside NNRP, with its own access checks. For other servers gonn would have to be a full news client. |
| **C. A separate gateway**, such as a generic WebSocket-to-TCP proxy | No change in gonn | One more thing to install, against the idea of a single executable |

**Recommendation: A.** It is what the goal asks for, and the only way that treats gonn and other servers alike. Read marks and full-text search, which NNTP does not have, come as a small HTTPS interface beside it.

Notes on A:

- There is no registered WebSocket subprotocol for NNTP in the [IANA registry](https://www.iana.org/assignments/websocket/websocket.xhtml) (there is for XMPP, SIP and MQTT). We would define our own name and document it.
- Articles are bytes in many character sets, so the messages must be binary. The decoding comes later ([MIME](#mime)).
- Browsers do not apply the same-origin rule to WebSockets. gonn must check the `Origin` header.
- Reaching **other** news servers means that gonn opens a connection for the browser. That must be limited to servers the operator has listed, or gonn becomes an open proxy ([G-04](gonn-demands.md#g-04--other-news-servers)).

### What gonn offers today

Checked in the code at `5e06171`.

| Need | Today |
|---|---|
| Serving a TypeScript app | Present for the peers' subscription app: Vite, Vitest, no framework, built into the executable, strict content security policy |
| Groups with counts | `LIST COUNTS` in one command; enough for the sidebar |
| Overview of a range | `OVER`: number, subject, author, date, Message-ID, references, bytes, lines. No `Xref`, so crossposts do not show. |
| `Xref` | Through `HDR Xref <range>`, as a second command |
| Article | `ARTICLE` by number or Message-ID; commands can be sent without waiting for replies |
| Posting, cancel, moderated groups | `POST`, with all checks on the server |
| Idle sessions | Closed after three minutes |
| Sessions | 128 at once by default |
| Login | `AUTHINFO USER/PASS` for each connection |
| Compression | None (`COMPRESS DEFLATE` is not offered) |

### Speed of the overview

gonn keeps no overview store. `OVER` reads each article from its buffer. Whether that is fast enough decides if "quickly through bulk news" can work, so it was measured with a temporary test that is not in the repository.

| Command | Time | Size |
|---|---|---|
| `OVER`, 200 articles | 10 ms | 41 kB |
| `OVER`, 1,000 articles | 35 ms | 208 kB |
| `OVER`, 20,000 articles | 0.69 s and 0.67 s | 4.3 MB |
| `HDR Newsgroups`, 20,000 articles | 0.50 s | 0.4 MB |
| 100 × `ARTICLE`, one after the other | 11 ms | |

*One run on an Apple M5 Max, articles of about 2 KiB, TLS over an in-memory connection, all data freshly written and so in the file cache, no other load.*

For a day's news in a group this is no obstacle. Two things are open: the time with a cold cache on the production disks, and the transfer of megabytes over a slow line. The app should ask for large groups in parts, show the first page as soon as it has it, and keep overview lines in the browser (IndexedDB), since they never change.

### Loading ahead

| While the reader | The app loads |
|---|---|
| looks at the menu of group A | The overview of group B |
| selects threads | The first article of each selected thread, then the rest |
| reads an article | The next articles of the selection |

Aim: Space always answers from memory. Only the first group after the start waits for the network.

### Read marks and settings

Read marks are the record of which articles a user has read: what `.newsrc` holds. NNTP leaves them to the client. nn kept them in `.newsrc` in the user's home directory, and selected and left-over articles in a second file, `.nn/select`. A browser can keep them too, but then the phone and the laptop disagree, and clearing the site data loses everything.

- **Where:** with gonn, on the server, for each reader account ([G-05](gonn-demands.md#g-05--store-for-read-marks-and-settings)). The browser keeps a copy and sends changes in groups, also when the page is closed.
- **What:** for each group the read ranges of article numbers, as in `.newsrc`: small, and easy to import and export. Then *later* and *selected* marks, rules, the order of the groups, and preferences.
- **Two devices at once:** "read" wins when ranges are merged, but an undo has to be a change of its own, or the other device brings the mark back.
- **Article numbers belong to one server.** Marks are kept for each server. If a server's numbers start again, the marks of the group are void.
- **Crossposts:** an article read in one group is read in all. The Message-ID names the article everywhere; `Xref` gives the numbers in the other groups ([G-06](gonn-demands.md#g-06--xref-in-the-overview)).

What somebody reads is private. Marks on the server show the operator which groups and articles a user reads. The handbook and the reader handout must say so, and the planned review of privacy and retention should cover it.

### MIME

**Decided by the operator on 2026-12-16:** an article is either plain or in MIME format, and the app decodes both. Binary newsgroups are out of scope.

There is a standard for MIME in news. The article format, [RFC 5536](https://www.rfc-editor.org/rfc/rfc5536.txt), makes MIME part of Netnews: section 2.3 says that a newsreader must meet the MIME conformance of RFC 2049 and must support RFC 2231, and should accept `Content-Disposition` and `Content-Language`. So news uses the same MIME as mail, with no variant of its own. nn predates this, and has no MIME apart from the experiment in its 6.8 beta.

What the app has to decode:

| Part | Standard | Treatment |
|---|---|---|
| Transfer encodings: `quoted-printable`, `base64`, `7bit`, `8bit`, `binary` | RFC 2045 | Decode. With an unknown encoding, offer the part only as a file. |
| Character sets | RFC 2045, 2046 | Decode each part by its own `charset` with the browser's `TextDecoder`. Show a notice if it does not know the name. |
| Encoded words in `Subject`, `From` and other fields | RFC 2047 | Decode **in the overview already**. Threads, search, rules and sorting work on the decoded text. |
| Long or encoded parameters, such as file names | RFC 2231 | Decode |
| `multipart/mixed` and unknown `multipart` types | RFC 2046 | Show the parts in order |
| `multipart/alternative` | RFC 2046 | Show `text/plain` if there is one, else the HTML as text |
| `multipart/signed` | RFC 1847 | Show the content and say "signed, not checked". Checking is part of the PGP item in `future-work.md`. |
| `message/rfc822` and digests | RFC 2046 | Show as an article inside the article |
| `text/plain; format=flowed` | RFC 3676 | Join the soft line breaks, keep quotation levels |
| `text/html` alone | | Show as text |
| Other parts: images, patches, PDF | RFC 2183 | One line with name, type and size, and a button to save. Show a small image only after a click. |

**Articles without MIME, or with wrong MIME.** [RFC 3977](https://www.rfc-editor.org/rfc/rfc3977.txt) (section 10) notes that articles contain 8-bit text with no hint of its character set, and allows servers to pass it on. So:

- Without MIME headers the article is plain text. If it has 8-bit bytes, try UTF-8 strictly, and if that fails take Windows-1252. Let the user choose another character set for a group, such as KOI8-R.
- The same rule holds for 8-bit bytes in headers and in the overview.
- Broken MIME, such as a missing boundary, must not hide the article. Show what can be decoded, and below it the rest as plain text.
- "Show source" gives the raw article.

**When posting**, the app writes MIME too: UTF-8 with the right headers, and encoded words in the header fields.

**Not supported**, as part of binary newsgroups: yEnc and uuencode, files split over several articles, and `message/partial`. Such an article appears as the text it is. An ordinary attachment in a discussion group is not a binary newsgroup and stays supported; gonn's default limit of 128 KiB for an article keeps it small.

The decoding happens in the browser, since gonn passes articles on unchanged, as RFC 3977 demands. It can be built and tested by itself, with a collection of real and broken articles. Whether to write it or to take a small library is open: the peers' app has no library at run time.

### Showing articles safely

Articles come from anyone.

- For HTML, show only the text, without markup. Never run scripts, and never load anything from another server.
- Trust neither the type nor the name of an attachment. Saving must not open it in the app's own origin.
- Limit the depth and number of MIME parts, so that a hostile article cannot stall the page.
- Put article text into the page only as text. Keep the strict content security policy of the present app.
- Links open in a new tab without a referrer, and show their real target.
- Fold long quotations, mark quotation levels, dim signatures. Handle `format=flowed`.
- Control characters and characters that reverse the writing direction in subjects and names must not disturb the row.

### Writing

Follow-ups and new articles go through `POST`: a text field with the quotation, the groups, and a preview. The errors of the server (`441` with its reason) are shown as they are. gonn's accounts have no mail address, so the app has to ask for a name and address for `From` once. Reply by mail can only open the user's mail program (`mailto:`). Every post shows the poster's IP address, and the app should say so before the first post. Behind the tunnel gonn must still see the browser's address, not its own ([G-02](gonn-demands.md#g-02--nntp-over-a-websocket)).

## A possible order

Each step is usable by itself.

1. **Read with nn's flow:** login, subscriptions, menu, reading with MIME, Space, labels, undo, mouse. Marks only in the browser. Needs G-01 and G-02.
2. **Every day:** marks on the server, rules, *later*, crossposts, phone. Needs G-03, G-05 and G-06.
3. **Take part:** follow up, post, cancel.
4. **Find:** full-text search. Needs G-07.
5. **Other servers.** Needs G-04.

Before step 1, a clickable prototype with a fixed set of real overview data would test the flow with two or three people, some of whom never used nn. The question to answer: do they understand that a click selects and does not open?

## How to tell that it works

| Measure | Target (proposal) |
|---|---|
| Keystrokes for a group of *t* threads, *r* rows per page, *s* selected | *s* + ⌈*t*/*r*⌉, as in nn |
| Space to new content, when loaded ahead | Under 50 ms |
| First menu after login, group with 1,000 new articles | Under 1 s on a home line |
| Wrong "marked read" | Always recoverable with one undo |
| Everything | Reachable without the mouse, and without single-letter keys |

## Open questions

For the operator. The recommendation comes first.

1. **Transport.** NNTP over a WebSocket, or a JSON interface? *Recommended: WebSocket.*
2. **Read marks.** On gonn for each account, or only in the browser at first? *Recommended: in the browser in step 1, on gonn in step 2.*
3. **Other news servers.** Only those the operator lists, or any the user types in? Who may use them: only users with an account on this gonn? *Recommended: a list, and only with an account here. It also settles where the marks are kept.*
4. **Seen becomes read.** Keep nn's default? *Recommended: yes, with undo, and a setting to turn it off.*
5. **Click on a row.** Select, as in nn, or open, as in mail? *Recommended: select; test it with the prototype.*
6. **Full-text search.** In this epic or one of its own? *Recommended: its own, since it touches storage and ingest.*
7. **Framework.** The present app has none. This one has much more state. *Recommended: decide after the prototype; the app must stay small and built into the executable.*
8. **Address.** Its own listener and name, or a path beside the peers' app? *Recommended: its own, so that reader logins and peer logins do not share an origin.*
9. **Guests.** Reading without an account? gonn's reader service always needs a login today. *Recommended: not in this epic.*

## Sources

- [nn(1), release 6.7.3](https://manpages.debian.org/wheezy/nn/nn.1.en.html): the manual, main source for nn's behaviour
- [nn's homepage](https://www.nndev.org/) and the [README of 6.8 beta](https://www.nndev.org/pub/nn-6.8/README)
- [Gnus manual, Pick and Read](https://www.gnu.org/software/emacs/manual/html_node/gnus/Pick-and-Read.html)
- [WCAG 2.1, Understanding 2.1.4](https://www.w3.org/WAI/WCAG21/Understanding/character-key-shortcuts)
- [RFC 5536](https://www.rfc-editor.org/rfc/rfc5536.txt), the article format, and [RFC 3977](https://www.rfc-editor.org/rfc/rfc3977.txt), NNTP
- [RFC 5256](https://www.rfc-editor.org/rfc/rfc5256.txt), threading
- [IANA WebSocket registries](https://www.iana.org/assignments/websocket/websocket.xhtml), [MDN on WebSocket](https://developer.mozilla.org/en-US/docs/Web/API/WebSocket/WebSocket), [Chrome on Direct Sockets](https://developer.chrome.com/docs/iwa/direct-sockets)
- gonn: [readers](../../docs/handbook/10-readers.md), [NNTP responses](../../docs/reference/nntp-responses.md), and the code in `internal/nntp`, `internal/management` and `web`

Not done: nn was not run, so nothing here comes from trying it. The MIME RFCs 1847, 2045 to 2047, 2049, 2183, 2231 and 3676 are named from knowledge and were not read again; read them before writing the stories. "Getting started with nn" and the FAQ on faqs.org could not be read, because the site asks for a check that the visitor is human.
