# Web newsreader

Approved by the operator on 2026-12-16.

## Problem statement

People who read news on gonn need a newsreader program, its setup, and one device that knows what they have read. Web interfaces for news usually copy a mail program or a forum, where each uninteresting thread costs a glance and a step. With hundreds of new articles a day, that does not work.

nn solved this in the terminal: choose from a page of subjects with single keys, then read only what you chose, with one key to go on. This epic brings that flow to the browser as a modern web app, for keyboard, mouse and touch.

Sources: the [research](research.md) with the flow, screens and keys; the [interface proposal](interface-proposal.md); the operator's decisions of 2026-12-16 ([list](research.md#decided)). What gonn has to do is the epic [reader interface](../2026-12-16-reader-interface/user-stories.md). The [plan](plan.md) says in which order the two run.

## Words

| Word | Meaning |
|---|---|
| **Menu** | The unread threads of one group, in pages |
| **Label** | The letter or digit in front of a row |
| **Selection** | Choosing threads in the menu; the first phase |
| **Reading** | Going through the chosen articles; the second phase |
| **Passed over** | Shown on a page that was left with Space, and not selected |
| **Later** | Kept unread until read or released |
| **Rule** | Selects or hides threads without being asked |

## Out of scope

- Full-text search and registration: epics of their own.
- Reading without an account: never.
- Other news servers, binary newsgroups, import and export of `.newsrc`.
- PGP, a tool for moderators, working offline, notifications.
- nn's folders, macros, layouts and shell commands.
- Languages other than English.

## Definition of done

- Each story works in the current Firefox, Chrome and Safari, against a real gonn, and from US-09 on also on a phone.
- All that a story adds can be reached by keyboard and by mouse or touch, and without single-letter keys.
- The logic (states, keys, pages, undo) is separate from the page and has Vitest tests, built test first. The same example answers serve gonn's tests and the app's.
- `make web-test` and `make check` pass, and `web/dist` is rebuilt and committed.
- The content security policy stays as it is. Nothing is loaded from other addresses.

## US-01 · A prototype shows that the flow works

As the operator, I can try the flow before it is built.

- A clickable page with a few hundred invented or public subjects has the menu, labels, Space, selection by click, the `▸` icon, and reading. It needs no server, and its code is thrown away.
- Two or three people try it, at least one who never used nn, with the task: get through three groups and read what interests you.
- Written down: whether they understood without help that a click selects, what Space does, and that passed-over articles are gone; and what they expected instead.
- With the result, the operator decides on the framework and on changes to these stories.

**Completion evidence.** `prototype.md` in this epic, with the observations and the decisions.

## US-02 · Log in and find my groups

As a reader, I open the page, log in once, and see where there is news.

- After login I see my groups in my order with the number of unread articles. The next visit starts there without a login.
- In my first visit, with no groups yet, I am led to the list of all groups. I filter it by name and description, and subscribe with one key or click.
- I can change the order by dragging and by keys, and unsubscribe, with undo.
- The message of the day appears once, until it changes.
- If the session has ended, I log in again and am back where I was.

**Completion evidence.** Tests for filter, order and the way back after a login. The first visit on a fresh account in a browser.

## US-03 · Choose from the menu

As a reader, I choose what interests me from a page of threads, one key each.

- A page has as many rows as fit, 36 at most, with the labels `a` to `z` and `0` to `9`. Nothing scrolls, and no row moves while the page is shown, also when new articles arrive.
- Each thread is one row with label, subject, author, number of articles and age.
- A label, or a click anywhere on the row, selects the thread; again, and it is released. Selection shows by more than colour.
- `▸` on the row, `→`, or `(` with the label opens the thread on the spot and shows its articles, which I can select one by one. `▾`, `←` or `)` closes it.
- `↑`, `↓` and `.` work row by row, Shift-click takes a range.
- `→` on an article shows it without leaving the menu.
- The page number and the number of selected threads are always visible.

**Completion evidence.** Tests for labels, pages of different heights, toggling, and partly selected threads. A check in three browsers.

## US-04 · Space goes on

As a reader, I get through all my news with one key.

- Space goes to the next page, after the last page to the selected articles, or without a selection to the next group with news. In an article it goes on by a screen with two lines of overlap, then to the next article, then to the next group.
- A button does the same and always says what comes next, such as "Read 5 threads".
- What I passed over is marked read when I leave the group. A setting turns this off. Enter goes on without marking.
- If I close the browser in the middle of a group, nothing that I did not read is marked read, and my selection is kept.
- A held Space scrolls within an article and does not run into the next one.
- `X` finishes all pages at once, `Z` reads now and comes back, `N` and `P` change the group, `G` goes to a group by name. After the last group I see that I am done.

**Completion evidence.** Tests of the whole flow as a sequence of keys against example answers, with the marks that are sent. The number of keys for the example in the [research](research.md#the-flow): nine.

## US-05 · Read without distraction

As a reader, I read one chosen article after the other.

- I see one article, its place ("thread 2 of 5, article 3 of 11"), and nothing of the list.
- An article is marked read when I go on from it.
- `n` and `p` go to the next and previous article, `k` skips the rest of the thread, `*` adds the rest of the thread, `=` or Escape goes back to the menu.
- Long quotations are folded and open with a click or key. Levels of quotation and signatures look different from the text.
- Links open in a new tab, without telling the other site where I came from.
- Attachments are listed with name, type and size; an image shows after a click.
- I can see the older articles of a thread, choose another character set, and see the source.
- An article that is gone is skipped with a short note.

**Completion evidence.** Tests for the order of articles and each key. The collection of articles from gonn's decoder, looked at in a browser. Article text with HTML, scripts and reversed writing direction does nothing.

## US-06 · Take it back

As a reader, I can undo a mark that I did not want.

- After marking, a message says what happened and offers undo, such as "142 articles marked read". `Ctrl`/`Cmd`+`Z` does the same.
- Undo brings back the articles and the selection before, also when I am already in the next group.
- It holds for the last ten actions while the page is open.

**Completion evidence.** Tests for undo after a page, a group, a thread and an unsubscription.

## US-07 · Keys that do not surprise

As a reader, I can trust the keys, whatever keyboard I have.

- `?` shows the keys of the current screen. Buttons name their key.
- Caps Lock does not turn a label into a command, and the app says that it is on.
- The keys follow the printed letters. On keyboards without Latin letters, labels work by position.
- In text fields, letters are text. After a click, Space still goes on.
- The app leaves the browser's own shortcuts alone.
- Single-letter keys can be turned off (WCAG 2.1, criterion 2.1.4). A screen reader announces rows, their state and the article.

**Completion evidence.** Tests with key events of US, German, French and Russian keyboards and with Caps Lock. A visit with a screen reader, and one without single-letter keys, written down.

## US-08 · No waiting

As a reader, I do not wait after Space.

- While I choose, the app loads the articles I selected; while I read, the next ones and the next group's menu.
- Space shows something new within 50 ms if it was loaded ahead.
- Without a connection, what is loaded can still be read. Marks wait and are sent later, and the app says so.
- Marks that were not sent yet are sent when the page is closed, as far as the browser allows.

**Completion evidence.** Tests with a slow, a broken and a returning connection. A measurement with a simulated delay of 100 ms.

## US-09 · Mouse, phone and looks

As a reader, I can use it on the sofa as well as at the desk.

- All screens work from the width of a phone upwards. On a phone, rows are large enough for a finger, the labels disappear, and the button for "go on" is under the thumb.
- The menu button of a row, or a right click, has what applies to a thread.
- Light and dark follow the system. Text size follows the browser. Contrast meets WCAG AA.
- It looks like a web app of today: calm, with room, one typeface for text and a fixed-width one for articles on request.

**Completion evidence.** A visit on an iPhone and an Android phone or their simulators, with screenshots in the epic. Contrast checked in both modes.

## US-10 · Keep for later

As a reader, I can put an article aside without losing it.

- `l` while reading, or `L` and the labels in the menu, keeps articles for later. They stay unread when I finish the group.
- They are in the menu of the next visit, with a sign, and in one list over all groups.
- Reading or releasing them ends it.

**Completion evidence.** Tests that finishing a group leaves them alone. Two devices show the same.

## US-11 · Let rules choose

As a reader, I see at once what always interests me, and never what does not.

- `K` on a thread or an article offers: hide or select; this thread, this subject or this author; this group or all; for how long. `K` and Enter hides the thread in this group for 30 days.
- Selected by a rule looks different from selected by hand. Pressing only Space then reads exactly those.
- The menu says how many threads are hidden, and shows them on request. Each hidden or selected thread names its rule.
- A list of all rules lets me change and delete them.

**Completion evidence.** Tests for the dialogue and its default. A visit with only Space reads the selected threads and nothing else.

## US-12 · Find

As a reader, I find a thread or a group without looking through pages.

- `/` in the menu filters by subject and author while I type. The result is a menu with labels, and I can select all matches.
- Escape returns to the page I was on, with my selection.
- `G` finds groups by parts of their name.

**Completion evidence.** Tests with accents, upper and lower case, and no match. 5,000 articles filter without a visible delay.

## US-13 · Come back after a holiday

As a reader, I am up to date again quickly.

- A group with more than 500 unread articles asks before the menu: all, the newest, the last days, only what rules select, or mark all read.
- One screen lists all groups with news, and takes one decision for each.
- Everything can be undone (US-06).

**Completion evidence.** Tests for each choice and the marks that it sends.

## US-14 · Write

As a reader, I can answer and start threads.

- `F` follows up, with the text quoted and the cursor below it. A button starts a new thread in the group. Only groups where I may post offer it.
- Before the first post I enter my name and address, and am told what others see of me, the address of my connection included.
- I see the groups the post goes to, and a warning if the author asked for answers elsewhere.
- A refused post shows gonn's reason, and my text is still there. Text also survives a reload.
- A post to a moderated group says that it waits for the moderator.
- `R` opens my mail program with an answer to the author.
- I can cancel my own articles.

**Completion evidence.** Tests that text survives errors and a reload. A post read with tin, and an answer from tin read here.

## US-15 · Learn it

As a new reader, I understand the app in a minute.

- The first visit explains the two phases and Space in three short steps on the real menu, and can be skipped.
- A handout for readers explains the app beside the other newsreaders, and that the operator can see what I read.
- The handbook says how to offer it.

**Completion evidence.** One of the people from US-01, or a new one, finishes three groups without help.

## Questions answered

The proposals below were approved with the stories.

1. **Who tries the prototype?** *Decided: you, and two people you choose, at least one who never used nn.* I cannot test with people.
2. **Images after a click:** *decided: yes.* It is the one exception to "text only". gonn passes on only four image types.
3. **Looks:** is there a design you like, or colours of the site? *Decided: a plain one, shown with the prototype.*
4. **English only:** *decided: yes, for now*, with all texts in one file so that others can follow.
5. **Two parts?** US-01 to US-08 make a newsreader for daily use at a desk; US-09 to US-15 complete it. *Decided: one epic with a stop in the middle, where you use it for a while and can change the second half.*

## Notes

- **The prototype can change this set.** If people expect a click to open, US-03 is the story to reconsider. The keyboard flow is not at risk.
- **Passed over means read** is what makes the app fast, and what will surprise people most. US-06 and the message in it are therefore in the first half.
- **Screen readers** use single letters themselves. US-07 tries one early, since this is hard to add later.
- **Example answers first.** With the documented answers of gonn's interface, the app can be built before gonn is ready.
