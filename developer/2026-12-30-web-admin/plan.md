# The web admin interface: the four epics

The operator asked for it on 2026-12-30: a web interface that complements the commands, with metrics, approvals, the management of groups, readers and peers, and of the spam filter. It comes in four stages. Each is an epic of its own, useful by itself, and can be released.

| Stage | Epic | At its end |
|---|---|---|
| 1 | [Foundation and metrics](user-stories.md) | You log in and see how the site does, now and over the last weeks. Peers see how their feed does. Nothing can be changed yet. |
| 2 | [Daily work](../2026-12-30-web-admin-daily/user-stories.md) | You approve control messages and unknown groups, and manage groups, readers and peers. |
| 3 | [Spam](../2026-12-30-web-admin-spam/user-stories.md) | You see what the filter found, set its checks and limits, and write and try rules. |
| 4 | [Settings and upkeep](../2026-12-30-web-admin-upkeep/user-stories.md) | Settings, keys, storage, moderators, message of the day, and the maintenance jobs. |

```mermaid
flowchart LR
  SF["Spam filter, stage 1<br/>(in progress)"] --> E3
  E1["1 · Foundation and metrics"] --> E2["2 · Daily work"]
  E1 --> E3["3 · Spam"]
  E3 --> E4["4 · Settings and upkeep"]
```

- **Stages 2 and 3 can run side by side.** They share only the menu of the app.
- **Stage 3 needs the [spam filter](../done/2026-12-29-spam-filter/tickets.md) in `main`**, since it shows what the filter's commands show.
- **Stage 4 needs the background jobs that stage 3 builds** for trying a rule. If stage 4 is to come first, that ticket (T-01 of stage 3) moves with it. It needs nothing of the spam filter.

## What holds for all stages

- **The commands stay complete.** The web can do less than the commands, never more. A site without the web interface loses nothing.
- **One implementation.** A change in the browser runs the same action in the daemon as the command, under the same locks and with the same checks ([ADR 0002](adr/0002-the-web-runs-the-actions-of-the-commands.md)).
- **What the web cannot do is a decision, not a gap** ([ADR 0003](adr/0003-what-only-the-commands-can-do.md)).
- **Read-only accounts see statistics only.** Every call needs full access unless its ticket says otherwise.
- **Every change is in the journal**, with who made it.
- **Text from strangers** (subjects, senders, group descriptions, the reasons in control messages) is shown as text, isolated in its direction, and never as HTML.
- **Everything works by keyboard, with a screen reader and on a phone.** Labels as in [future work](../future-work.md#accessible-pages-that-work-on-phones).
- **English only**, like the rest of gonn.

## Decided while planning

The first four rows are the operator's decisions of 2026-12-30. The operator was not asked about the others, and each can still be changed before its stage starts.

| Decision | Reason |
|---|---|
| At `/admin/` on the normal web port, behind a login | [ADR 0001](adr/0001-admin-on-the-web-port-with-accounts-of-its-own.md) |
| Admin users are managed like readers, with `gonn admin`, and have full access (the default) or are read-only, for statistics | The same |
| The welcome page has the three web interfaces at the top, set apart from the documentation below | US-08 of the [stories](user-stories.md) |
| Peers see their own statistics in their app, and the site's where gonn has none for each peer. They are partners, so that is no leak | US-09 of the stories |
| Off by default (`web.admin`) | As `web.readers` |
| Only the commands manage admin users, not the web | [ADR 0003](adr/0003-what-only-the-commands-can-do.md) |
| No second factor | See the notes in the [stories](user-stories.md#notes) |
| The interface is private to the app, and scripts use `--output json` | [ADR 0002](adr/0002-the-web-runs-the-actions-of-the-commands.md) |
| gonn keeps a small history of its metrics by itself | [ADR 0004](adr/0004-a-short-history-of-metrics.md) |
