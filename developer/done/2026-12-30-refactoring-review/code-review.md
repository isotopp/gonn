# Code review: refactoring

Reviewed on 2026-12-30: `13883f10` to `1d2547d1`, by somebody who had written none of it. Old and new were run side by side. **Behaviour stayed the same where it should. Nothing high or medium.**

| Finding | Result |
|---|---|
| `gonn spam show` can end before the text does, without a word, since a hidden character takes more room now. Only with a raised `max-bytes` | **Fixed** in `29d1c34a`: the last line says so, by the same rule as in the browser |
| `gonn spam rule try` shows hidden characters too, and no document said so | **Kept,** and documented |
| The error for `pending:` in `groups.yaml` said to delete the entries, but the key has to go too | **Fixed** |
| Three small things in comments and the handbook | **Fixed** |

## Compared, and equal

- 15 varied articles through all commands of the spam filter and the review list, in text and JSON.
- 120,000 random articles through the views of an article, 359,420 addresses through the rule of the browser and that of gonn.
- 124 actions, each with 24 sets of arguments. The order of two checks differs if two arguments are wrong at once, which neither a command nor the browser sends.
- 1,035 raw requests to the three JSON interfaces: only the two new headers and one longer text differ.
- The race detector is clean for all packages that changed, and for a daemon under reloads and changes of rules.

## Is it simpler?

`cmd/gonn` has 8,859 lines without tests, and 10,278 before. What moved has narrow interfaces: `spamdesk` eight and six methods with typed values. Nothing dead or double was found.

## Not checked

Linux and load after these changes. Mutations of the table of locks.
