# Loose ends: user stories

Status: approved by the operator on 2026-12-29.

## Problem statement

Earlier epics left small things open. The operator went through the list on 2026-12-29 and chose these:

- A peer that sends only oversized or badly framed articles costs bandwidth, and no counter shows it. Offers that gonn puts off are not counted either, so while admission is stopped no article counter moves.
- A peer that is paused, removed and set up again starts paused. It gets nothing until somebody notices.
- The command paths of before the operator-interface epic still work, although they were announced to go. The handbook still explains upgrades from releases that no site runs.
- The docs have no list of the log messages, explain four things in full in two or three places, and have lists that no test compares with the code.

## Out of scope

- Web review of control messages, a coverage explorer, a tool for moderators: later, when the need arises.
- New log messages, and other wording for those there are, except where one turns out to be wrong.
- The JSON interfaces `/peers/api/v1/` and `/readers/api/v1/`. They stay as they are.

## US-01: The counters show what a peer costs

As the operator I see in the statistics when a peer sends articles that gonn cannot take, and when gonn puts offers off.

- A transferred article that is too large or badly framed counts as `rejected`, once, with `IHAVE` and with `TAKETHIS`.
- Offers that gonn defers have a series of their own, by reason: another peer is sending the article just now, admission is stopped, or the article store gave an error. The first is normal and the others are not.
- `gonn stats` shows both, in text and JSON. `gonn_articles_total` keeps its meaning otherwise.

Evidence: a session test for each case that reads the counters; the tables in `metrics.md`.

## US-02: A pause ends with its agreement

As the operator I can set up a peer again and it works, whatever I did to it before.

- Removing the agreement of a direction clears the pause of that direction, and not of the other.
- Changing an agreement keeps the pause.
- `peer remove` with all of its forms does the same, and the depeering handout still works as written.

Evidence: tests that pause, remove, set up again and transfer an article.

## US-03: The old command paths are gone

As a user of the command line I find one path for each command.

- `gonn operator …` and `gonn user …` are unknown commands. The code for them goes.
- The table of deprecated paths goes from `cli.md`, and no page and no example uses an old path.
- "Notes for particular upgrades" in chapter 16 keeps the part on the one NNTP listener pair, since gonn still migrates that `site.yaml`. The older parts go. Rules in them that still hold, such as the modes of secret files, are in their own chapters; what is missing there is moved.
- The changelog names this under "Action required".

Evidence: a test that the old paths are refused; the docs tests; a search for the old paths.

## US-04: Every log message is explained

As the operator I look up a line from the journal.

- A page `reference/log-messages.md` has each message: level, text, fields, what it means and what to do, grouped by area.
- A test compares the page with the log calls in the code, both ways.
- In the same way, tests compare the metrics table and the NNTP reply texts with the code.

Evidence: the tests fail when an entry is taken out of a page, and when one is added to the code.

## US-05: The docs say each thing once

As a reader of the docs I find one full explanation, and links to it.

- The sync round, the login limits and the `checkgroups` script are explained in the handbook, and the reference keeps the tables. The admission states are explained in `metrics.md`, which has the full table.
- `cli.md` keeps the commands. The JSON fields go to `json-output.md`, and `checkgroups` gets a page of its own.
- Chapter 14 loses the comparison with a build without the sync round. The latencies and the rates stay.
- Links to moved sections lead to the new place.

Evidence: the docs tests; a table in the report that says where each removed paragraph is now.

## Notes

- **Order.** US-01 to US-03 are independent and can start any time. US-04 and US-05 come last, after signed control messages, header search and legacy feeds are in `main`: all three add commands, metrics and log messages.
- No decision here needs an ADR. The reasons are in the [review of the docs](../done/2026-12-16-closeout/docs-review.md#proposals-for-the-operator), proposals 1 to 9.
