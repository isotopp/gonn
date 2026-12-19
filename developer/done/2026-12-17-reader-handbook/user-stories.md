# A handbook for readers

Revised on 2026-12-18, after the newsreader was released in v0.4.0, and approved by the operator that day as a whole set, with the answers below. The first draft of 2026-12-17 waited for the newsreader; this one is written against the app as it is.

## Problem statement

People who read news on a gonn site get [handouts](../../../docs/handouts/readers/) with blanks that the operator fills in. They are long, and they hold two kinds of text in one:

- **What is true on every site:** what news is, how to set up Thunderbird or tin, how the newsreader in the browser works, what a post reveals.
- **What is true only on one site:** server, ports, how long articles are kept, limits, contacts.

The operator has to send all of it, and every site carries its own copy of the general part. The newsreader has its own help (`?` and three steps on the first visit), but it does not lead to anything longer. Its section in the handout is the only explanation of rules, keeping for later and catching up after a holiday.

This epic adds the handbook for readers at `/handbooks/reader/`, kept free for it since the [handbook for peers](../2026-12-17-peer-handbook/user-stories.md) made room for further handbooks. The general text moves there, and the handouts keep only what differs from site to site.

The operator will fine-tune the newsreader after some use, so its keys may still change. The handbook must not drift from the app unnoticed.

## Out of scope

- Changes to the newsreader, except the link to the handbook (US-06).
- A guide to the readers' interface for programs. Its [reference](../../../docs/reference/reader-api.md) stays the place for that.
- The values of one site, such as its name, ports, limits and rules. They stay in the handouts.
- The handout for moderators.
- Languages other than English.

## Definition of done

- Each criterion holds on the pages of a running daemon, and the evidence it names is in the epic.
- Steps in a program were tried with that program, and the version is written down in the epic.
- The pages use no words of server administration without explaining them.
- `make check` and `make web-test` pass on the merged result.

## US-01 · Understand what news is

As a new reader, I understand what I have been given an account for.

- The handbook explains groups, threads, crossposts and follow-ups, moderated groups, and why articles disappear after a time, in one short chapter.
- It says how news differs from mail and from a web forum: many servers, no owner of a group, and no taking back.
- It has the customs: quoting, subjects, crossposts with `Followup-To`, and reading before writing.

**Completion evidence.** Somebody who never used news reads the chapter and explains in their own words what happens to a post, or this is marked as awaiting the operator.

## US-02 · Read with a program

As a reader, I can set up a newsreader program with the values from my operator.

- Thunderbird and tin step by step, and what to look for in any other program.
- A refused login, groups that are missing, and old articles that are gone, each with cause and remedy.
- That a program and the newsreader in the browser do not know what was read in the other.

**Completion evidence.** Both programs set up by these steps against a daemon.

## US-03 · Use the newsreader in the browser

As a reader, I get more out of the newsreader than its first visit shows me.

- The idea first: choose, then read, and Space goes on. **What I passed over is marked read**, what that means when I leave a group early, how to undo it, and the setting that turns it off.
- A chapter for each task: subscribe and sort, choose, read, keep for later, rules, find, after a holiday, write and take back.
- The way without single keys: mouse, phone, screen reader, and the setting that turns single keys off.
- Logging in on several devices, a lost device, and what happens to a draft at logout.
- The text of the handout's section on the browser moves here and is not kept twice.

**Completion evidence.** Each chapter gone through in the newsreader at a desk and at the width of a phone.

## US-04 · Keys that match the app

As a reader, I can trust the table of keys in the handbook.

- One page lists all keys of the newsreader by screen, with what each does.
- A test compares the page with the app's own list of commands, and fails when a key is added, removed or changed in one and not in the other. The error says which page to change.

**Completion evidence.** The test fails when one key in the app is changed, and passes again after the page is.

## US-05 · Write, and know what others see

As a reader, I know before my first post what it reveals and that it stays.

- Posting, answering, moderated groups, cancelling and replacing, in a program and in the browser, with the server's messages and what they mean.
- What a post shows to everybody, the address of the connection included, and what it does not show.
- What the operator can see, separately for programs and for the newsreader in the browser.
- Where a limit or rule depends on the site, the page says so and leads to the operator.

**Completion evidence.** The messages are compared with the code. The statements on privacy are compared with [chapter 15](../../../docs/handbook/15-security.md#what-you-can-see-of-a-reader) and with the headers of a real post from a program and from the browser.

## US-06 · Find the handbook

As a reader, I reach the right page from where I am.

- The help of the newsreader (`?`, and **More** on a phone) leads to the handbook in a new tab. Neither the place in a group nor a draft is lost by that, also where the browser opens it in the same tab.
- `/`, `/handbooks/` and [chapter 10](../../../docs/handbook/10-readers.md) name the handbook.

**Completion evidence.** The links followed in a browser, also in the middle of a group and with a half-written post.

## US-07 · The handouts become short

As the operator, I send a new reader one page.

- The handout for readers has the values of the site: server, ports, username, groups, how long articles are kept, limits, rules of its own, contacts, and what the operator keeps of the web interface. For everything else it leads to the handbook.
- The handouts on posting and on cancelling are gone, or keep only what differs from site to site.
- The handout still works for a site that does not offer the web listener. There the links lead to the public source on GitHub.
- The pages that lead to the handouts lead to the right place afterwards.

**Completion evidence.** One filled-in handout for a site with and one without the web listener. A search finds no explanation in two places.

## Questions answered

The first draft asked three questions. With the newsreader released, these answers were approved with the stories:

1. **Part 1 now, the newsreader later?** *Both now, in one set.* The newsreader exists, so there is nothing left to wait for. The danger that the fine tuning changes the keys is met by US-04.
2. **Who explains the newsreader?** *The handbook.* US-15 of the newsreader asked for the explanation in the handout, and it is there today. US-03 moves it into the handbook, and US-07 leaves the handout with the values of the site. The approved story of the newsreader is fulfilled either way, so it needs no change.
3. **Sites without the web listener?** *Their handout links to the public source on GitHub.* The other way would keep every text in two places.

## Notes

- **Fine tuning first?** If you plan large changes to the newsreader soon, US-03 can wait for them, and the rest can go ahead. The test of US-04 catches changes of keys, but not changes of behaviour.
- **The work is mostly moving text.** Most of US-03 and US-05 exists in the handouts and in [chapter 10](../../../docs/handbook/10-readers.md). The new writing is US-01, the chapters on rules, finding and catching up, and the test of US-04.
- **Two places to read about privacy.** The handout has the operator's own retention times, and the handbook explains what each kind of data is. A reader needs both, so they link to each other.
