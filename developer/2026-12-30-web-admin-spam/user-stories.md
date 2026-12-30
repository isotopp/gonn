# Web admin, stage 3: spam

Status: approved in advance by the operator on 2026-12-30.

## Problem statement

The [spam filter](../done/2026-12-29-spam-filter/user-stories.md) begins by reporting. The operator has to read what it found, judge whether it is right, and then switch checks to `drop`, set limits and write rules. Nobody but the operator learns of a wrongly dropped article. So the work is mostly looking: at many hits, at the articles behind them, and at what a rule would do before it does it. That is hard in a terminal.

This epic brings the filter to the web admin interface of [stage 1](../2026-12-30-web-admin/user-stories.md). The [plan](../2026-12-30-web-admin/plan.md) has what holds for all stages.

## Out of scope

- New checks, and everything in stages 2 and 3 of the filter itself. When they come, they add their part here.
- Suggested rules or limits, and learning from decisions.
- Giving a dropped article back to its groups. gonn never moves articles.
- Reporting spam to others.

## US-01: See what the filter does

As an operator, I want to see how much spam there is, where it comes from, and what catches it.

- An overview with, for each check, its mode, its limits, and the hits of the last day and week, reported and dropped apart.
- Charts of hits by check, by peer and by rule over the periods of stage 1. Floods that run now are on top.
- The overview page of the site mentions a running flood, a filter that fails, and rules that are past their date.

- Read-only accounts see this overview, since it is numbers only, and none of the pages below.

Evidence: a flood on a test site that shows up, and is gone from the top when it ends.

## US-02: Judge the hits

As an operator, I want to go through the hits quickly and find those that are wrong.

- The list has time, sender, subject, groups, what was done, by which check or rule, and the count against the limit. I can filter by check, rule, peer, account and action, and go back as far as the list does.
- The hits of one flood are one row that opens.
- One hit shows the article: header and text, decoded, as text, with links that are not links, no pictures, and nothing loaded from elsewhere. Attachments are named and not opened. It has all hits of the article and where it came from. For a dropped one, gonn shows the copy while there is one.
- From there I go on to a rule that lets such articles through, or one that drops them, with the fields filled in.
- Given a Message-ID, the page says what became of the article. That answers a peer who asks.

Evidence: a reported, a dropped and a vanished article; one with HTML, a script, a tracking picture and characters that turn the direction of writing.

## US-03: Set checks and limits

As an operator, I want to change a limit knowing what it would have done.

- Each check can be set to `off`, `report` or `drop`, and its limits changed. It takes effect at once. The defaults are shown, with a way back to them.
- **Next to a limit stands what it would have meant:** how many of the hits that gonn remembers are above the new limit. For a lower limit the page says that gonn has no numbers on what was below the old one.
- Before a check goes to `drop`, the page shows its latest hits and says that peers and authors of dropped articles are not told.
- If the group `spam` has no buffer yet, the page says how much space it takes, and asks, as the command does.
- The exemption of moderated groups, the groups that take binaries, and the peers whose articles are only reported can be set here too.

Evidence: a check that goes from `report` to `drop` and back, with the articles of a peer that are treated accordingly; a no to the buffer that changes nothing.

## US-04: Write and try rules

As an operator, I want to write a rule and see what it hits before it counts.

- The list has the rules with action, field, pattern, groups, comment, end date, and how often and when each last hit. Rules that never hit and rules past their date can be found.
- Add, change and remove a rule. An error in a pattern is shown while I type, with its place.
- **Try a rule before saving it**, on the stored articles of the last 7 days or as long as I say. The hits come in while it runs, with the number of articles looked at. I can stop it. It does not hold up the peers.
- I can also try it on one article, and see which part matches.
- A new rule is `report`. If I save one as `drop` or `accept` that was not tried in this form, the page says so and asks.
- If the file was edited by hand and not loaded, nothing is overwritten, and the page says what to do.

Evidence: a rule from the first letter to the first hit; a try over many articles that is stopped; a pattern that stalls other engines.

## US-05: The documentation says it

- The chapter on the filter shows the way in the browser for each of its steps: read the reports, find the errors, write a rule, switch a check to `drop`.
- The chapter on the web admin interface has background jobs and how to stop them.

## Definition of done

- The criteria hold with the evidence named. `make check` and `make web-test` pass on the merged result. The epic adds at most 3 seconds to `make check`.
- `make load` with a try running loses at most 5 % against the same without one.
- A security review of how articles are shown is in `security-review.md`, with its findings resolved.
- `demo.md` takes a flood from the first report to the drop, and a wrong hit to the rule that lets it through. `CHANGELOG.md` has the entry.

## Notes

- **This epic starts when stage 1 of the filter is in `main`.** Its settings, commands and lists are taken from the [tickets](../done/2026-12-29-spam-filter/tickets.md) as approved. If they change on the way, this plan is checked again first.
- Whether the limits are good can be seen only after some weeks of reports. Using this page is how stage 2 of the filter finds its limits.
