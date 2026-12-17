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
