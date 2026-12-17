# A handbook for readers

Draft of 2026-12-17, not approved yet. The operator decided on that day that this epic waits for the newsreader.

## Problem statement

People who read news on a gonn site get [handouts](../../docs/handouts/readers/) with blanks that the operator fills in. They tell how to set up a newsreader program, how to post and how to cancel. Nothing says how to use the newsreader in the browser, since **that newsreader is not built yet**. What is in `main` is gonn's side of it, the [reader interface](../2026-12-16-reader-interface/user-stories.md), and a clickable [prototype](../2026-12-16-web-newsreader/prototype/index.html) with invented articles. `/readers/` shows a placeholder. The [epic of the app](../2026-12-16-web-newsreader/user-stories.md) has approved stories but no tickets: they wait for people to try the prototype, and its [record](../2026-12-16-web-newsreader/prototype.md) is still empty.

This epic adds the handbook at `/handbooks/reader/`, which is kept free for it. The work has two parts: what is true whatever program one reads with, and the chapters on the newsreader, which wait for it.

It needs US-01 of the [handbook for peers](../2026-12-17-peer-handbook/user-stories.md), which makes room for further handbooks.

## Out of scope

- The newsreader, and its help on the page: the keys shown with `?` and the first visit belong to its own epic.
- A guide to the readers' interface for programs. Its [reference](../../docs/reference/reader-api.md) stays the place for that.
- The values of one site, such as its name, ports, limits and rules. The handbook is the same on every site, so these stay in the handouts.
- The handout for moderators.
- Languages other than English.

## Definition of done

- Each criterion holds on the pages of a running daemon, and the evidence it names is in the epic.
- Steps in a program were tried with that program, and the version is written down in the epic.
- The pages use no words of server administration without explaining them.
- `make check` passes on the merged result.

## Part 1: can be written now

### US-01 · Understand what news is

As a new reader, I understand what I have been given an account for.

- The handbook explains groups, threads, crossposts and follow-ups, moderated groups, and why articles disappear after a time, in one short chapter.
- It says how news differs from mail and from a web forum: many servers, no owner of a group, and no taking back.
- It has the customs: quoting, subjects, crossposts with `Followup-To`, and reading before writing.

**Completion evidence.** Somebody who never used news reads the chapter and explains in their own words what happens to a post, or this is marked as awaiting the operator.

### US-02 · Read with a program

As a reader, I can set up a newsreader program with the values from my operator.

- Thunderbird and tin step by step, and what to look for in any other program.
- A refused login, groups that are missing, and old articles that are gone, each with cause and remedy.

**Completion evidence.** Both programs set up by these steps against a daemon.

### US-03 · Write, and know what others see

As a reader, I know before my first post what it reveals and that it stays.

- Posting, answering, moderated groups, cancelling and replacing, with the server's messages and what they mean.
- What a post shows to everybody, the address of the connection included, and what it does not show.
- What the operator can see, separately for programs and for the newsreader in the browser.
- Where a limit or rule depends on the site, the page says so and leads to the operator.

**Completion evidence.** The messages are compared with the code. The statements on privacy are compared with [chapter 15](../../docs/handbook/15-security.md#what-you-can-see-of-a-reader) and with the headers of a real post.

### US-04 · The handouts become short

As the operator, I send a new reader one page.

- The handout for readers has the values of the site: server, ports, username, groups, time that articles are kept, limits, rules of its own, contacts. It leads to the handbook for everything else.
- The other two handouts for readers are gone, or have only what differs from site to site.
- The handout still works for a site that does not offer the web listener. There the links lead to the public source on GitHub.
- The chapters that lead to the handouts lead to the right place afterwards.

**Completion evidence.** One filled-in handout for a site with and one without the web listener. A search finds no explanation in two places.

## Part 2: waits for the newsreader

### US-05 · Use the newsreader

As a reader, I get more out of the newsreader than its first visit shows me.

- The idea first: choose, then read, and Space goes on. **What I passed over is marked read**, and how to undo it.
- A chapter for each task: subscribe and sort, choose, read, keep for later, rules, find, come back after a holiday, write.
- All keys in one table, and the way without keys: mouse, phone, screen reader.
- Logging in on several devices, and what to do about a lost one.

**Completion evidence.** Each chapter gone through in the newsreader at a desk and at the width of a phone. The table of keys is compared with the app's.

### US-06 · Find the handbook from the newsreader

As a reader, I reach the right page from where I am.

- The newsreader's help leads to the handbook, in a new tab.
- `/`, `/handbooks/` and chapter 10 name the handbook. The sentences that say the newsreader is not ready are gone.

**Completion evidence.** The links followed in a browser, also in the middle of a group.

## Open questions

1. **Part 1 now, or everything after the newsreader?** [Future work](../future-work.md#a-handbook-for-readers) says it makes most sense once the newsreader exists. *Proposal: wait with both parts, until US-01 to US-08 of the newsreader are in use.* The handouts cover part 1 today, and few readers exist who would miss it. Part 1 alone is possible at any time, if you want shorter handouts sooner.
2. **Who explains the newsreader?** US-15 of its epic asks for a handout that explains the app. *Proposal: this handbook replaces that handout*, and US-15 keeps the first visit and the chapter for operators. That changes an approved story, so it needs your yes.
3. **Does the handbook lose its value on sites without the web listener?** *Proposal: accept the link to GitHub there.* The other way is to keep the full handouts beside the handbook, with every text in two places.

## Notes

- **The stories of part 2 follow the newsreader's stories**, not a program that can be looked at. Its prototype may change them. Read this part again before its tickets are written.
