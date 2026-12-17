# The prototype and what people did with it

For [US-01](user-stories.md#us-01--a-prototype-shows-that-the-flow-works). The page is [`prototype/index.html`](prototype/index.html): one file, opened straight in a browser. Nothing is sent or stored; a reload starts again. The five groups with 383 articles are invented. The code will be thrown away.

It has the groups, the menu with labels, Space, selection by key and click, opening of threads, reading, undo, and a help page. It does not have login, rules, "later", search, posting, or support for screen readers.

## How to test

Two or three people, at least one who never used nn. Fifteen minutes each.

1. Open the page and say only: **"This is a news page. Get through three groups, and read what interests you."** Do not explain Space, the letters or the icon.
2. Watch, and do not help until somebody is stuck for a minute.
3. Afterwards ask:
   - What does a click on a line do? Did you expect that?
   - What happened to the lines you did not choose? Is that all right?
   - What would you have liked to do, and could not?
4. Then show the keys (`?`) and let them do one more group.
5. "Copy the log of this visit" on the list of groups gives every step with its time. Paste it below if it helps.

## Observations

| Who | Used nn before? | Click selects: understood? | Space or button: understood? | "Passed over is read": noticed, accepted? | Wished for |
|---|---|---|---|---|---|
| | | | | | |

## Decisions

The operator approved the prototype on 2026-12-17, without changes to the flow. No trial with other people was recorded, so the table above stays empty.

- **Added by the operator:** ARIA labels, and classes and ids that make it easy to theme the app later. [The tickets](tickets.md#for-every-ticket) say what that means.
- **Framework: Preact**, with views in `.tsx`. The operator named none, so this was chosen when the tickets were written. It is small, works with the content security policy, and is checked by the `tsc` that we have. It changes only what differs on the page, so the focus and the announcements of a screen reader survive an update. The logic does not import it, and could keep working with another one.
