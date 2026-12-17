# Code review

An independent review of the branch at `2cff2bf`, on 2026-12-17, found 20 faults. All were right and are fixed. The tests for the logic fail on the code before.

| No. | Finding | Result | Commit |
|---|---|---|---|
| 1 | After another user logs in in a second tab, the first tab sends its marks to the new account | gonn is asked whose session it is when the page gets the focus back, before anything is sent again after a pause, and before each change while the page has no focus. Another user gets a new page, and is told what was lost. [T-08](reports/T-08.md#decided) says what remains. | `e63b1e8`, `95840bf` |
| 2 | An undo is lost if its marks wait while the connection returns | A menu is not loaded again while marks of its group wait, but as soon as they are in | `e63b1e8` |
| 3 | Finishing a group marks what the menu never showed | Only numbers of the menu are sent. Cancelled numbers are cleared when a new menu has nothing at all. If articles stay that the reader kept, they are not cleared, but the group is not offered again for them. | `e63b1e8`, `95840bf` |
| 4 | A logout and a reload of the login page lose waiting marks and subscriptions | Both ask first | `e63b1e8` |
| 5 | A setting that could not be saved is lost | It is kept, told, and sent again when the connection is back, or after 30 seconds if gonn was busy | `e63b1e8` |
| 6 | Articles that rules hide look as if they were read elsewhere | They stay unread | `e157179` |
| 7 | At page close, too many requests, and a wrong order within a group | One request for each group, five at once. With more groups the others follow only if the page lives on; the browser asks before. | `e63b1e8` |
| 8 | Late answers and the place of the old user reach the new one | Answers of an ended login are dropped, and the new user starts at his groups | `e63b1e8` |
| 9 | The message of the day counts as seen in a group, where it does not show | It must have been on the screen | `e63b1e8` |
| 10 | Space skips a group whose menu is not here | It waits, or loads the menu again | `e63b1e8` |
| 11 | An old failure of loading ahead is shown as a new one | The menu is loaded again | `e157179` |
| 12 | An article stays failed after the login | It is loaded again | `e63b1e8` |
| 13 | Pages passed with Space are not marked with `N`, `P`, `G` or "Groups" | They are, with a way back, but not the page on the screen. The same goes for the browser's back button. | `e63b1e8`, `95840bf` |
| 14 | Keys in the list of character sets move the article | Only the filter for groups gives its arrows and Escape away | `e63b1e8` |
| 15 | After the last group the focus is lost, and nobody hears "You are done" | The page has the focus, and a live region says it | `9d3a47c` |
| 16 | The message with "Undo" goes while the focus or the pointer is on it | It stays until up to two seconds after they left | `e63b1e8` |
| 17 | No note on reversed writing in subject and sender | There is one, also for articles inside an article | `159bae9` |
| 18 | A held `(` opens the wrong thread | Repeats are ignored | `e63b1e8` |
| 19 | `THEMING.md` does not match the app | Rules weigh two classes at most, all classes are listed, and tests hold both | `9d3a47c` |
| 20 | What belongs to one login is reset by hand | Each login gets everything new. Subscriptions have a class of their own, and `line.ts` holds the way to gonn. | `e63b1e8` |

Found while fixing: if marks got no answer but other requests did, the app asked without end. It now waits two seconds at least (`9d3a47c`).

## Second half

An independent review read the changes from `24517db` to `719e28e`, T-10 to T-16, and found 21 faults. All were right, and all are corrected. Each has a test that failed on the code of `719e28e`. Findings 1, 3, 5 and 7 were also tried in a browser against a real gonn.

| No. | Finding | Result | Commit |
|---|---|---|---|
| 1 | An old tab, or an untouched form, deletes the draft of another user or tab | A tab takes away only what it kept of the form itself, never writes over the text of another user, and looks into the store at each login | `5fda845` |
| 2 | H loses what the reader did before the answer came | It carries over all marks and selections, and waits for marks that gonn does not have | `19363a3` |
| 3 | Undo loses what was selected after the action | Only the difference that the action made is taken back, also in a newer menu | `19363a3` |
| 4 | `n` in "Kept for later" marks an article read that did not load | It stays in the list | `a15c717` |
| 5 | A post goes out under another name than the form shows | The app asks when the form opens and before the post. If the name differs, it shows the new one and does not send | `5fda845` |
| 6 | An undo that gonn refuses for good blocks all before it | It says why and is dropped. None is offered for a rule that had ended | `19363a3` |
| 7 | A long `Retry-After` locks the form for minutes | A wait of more than 5 seconds is told at once, for all calls. A post is tried twice at most | `5fda845` |
| 8 | Undo of `l` marks an article read that the menu does not have | It is unread | `19363a3` |
| 9 | Mail can go to a second address that a stranger wrote | Only one plain address is taken. An address with a comma never passes | `5fda845` |
| 10 | A long subject is cut within a character | It is cut between characters | `5fda845` |
| 11 | Undo can delete an older rule that says the same | The new rule waits for the list of rules | `19363a3` |
| 12 | Catching up with marks that wait is called a success | It stops and says why | `a15c717` |
| 13 | A phone waits for a label that nobody sees | Keeping takes the row of the cursor, and opening by label is left out | `19363a3` |
| 14 | H ends a search | It is refused there, as X is | `19363a3` |
| 15 | An open row menu changes to another thread | It goes by the thread, not by its place | `19363a3` |
| 16 | The introduction skips its first step | It looks for what is new since it began | `a15c717` |
| 17 | Enter does nothing in the question before a very long menu | It answers, as Space does | `19363a3` |
| 18 | Notes in the form can be wrong | They follow the groups that the reader enters. For an unknown group the app loads the list of all groups | `5fda845` |
| 19 | A name, address or groups alone are no draft | They are | `5fda845` |
| 20 | Names of groups from strangers can turn the text around | Each is in a `<bdi>` | `5fda845` |
| 21 | A quotation for mail can be empty | It is cut at a line, a word, or a character, so that enough is left | `5fda845` |

Two limits stay:

- Between the question for the name and the post there is a moment in which another device can still change it. Only gonn could close it, with a new field in the request.
- The browser keeps one draft. If another user is writing in another tab, the text of the first one is not kept, and the page warns before it closes.
