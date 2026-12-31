# Code review: monitoring and the journal

Reviewed on 2026-12-31: `8b0b50db` against `work/refactoring`, by somebody who had written none of it. **Nothing critical or high, one medium finding.** All are fixed.

| Finding | Result |
|---|---|
| Medium: an article that breaks the peer's session wrote two lines to the log for each good article in between | **Fixed** in `f081cbac`: the same failure once an hour, and "restored" only after 30 s without one |
| An admin account that logs in very often could push out all other logins | **Fixed** in `ca477e71`: 200 a day are entered for each admin, 50 for each reader and peer, and one entry says that there were more |
| The logins of a reader stayed if the account went while gonn was stopped | **Fixed** in `ca477e71` |
| "Sync stalled" for ever with a `sync.interval` of 5 minutes or more | **Fixed** in `a6738a49`: counted from when the round was due |
| The page of failed logins showed old numbers during an attack | **Fixed** in `78b538b0`, and seen in a browser |
| The filter for logins found nothing while the page showed changes | **Fixed** in `ca477e71`, and seen in a browser |
| A failed expiry stayed an alert after somebody had repeated it by hand | **Fixed** in `0a4a4ebe` |
| Near the limit of free space, the overview gave the wrong reason, and a disk that could not be read was forgotten | **Fixed** in `10ac807f` |
| A mail server with a password in its address was refused, but was in the journal. Older than this epic | **Fixed** on `work/security` in `6e26deae` |
| A test of long ranges failed now and then. Older than this epic | **Fixed** on `work/security` in `4e15b6b3`: 300 of 300 runs pass |

**What stays:** one admin can still fill most of the list of logins in 90 days, and two can push out others. A restart begins the count of a day again.

## Found right

- Mistyped names and passwords are in none of the journal, the database and the metrics. The log has mistyped names, as before.
- A known and an unknown name get the same answer in the same time.
- Upgrades from v0.9.1 and from schema 21, ten kills during the start, and a full disk: no entry lost.
- No data race, no lock held while the journal is written, nothing new for each article but counters.
- Both JSON interfaces with a version are unchanged.

## Speed

Three runs each in turn with `work/refactoring`, nothing else running: ingest 70,700 to 74,000 articles/s, and 54,700 to 70,500 without; relay 29,300 to 29,700, and 28,600 to 29,400 without. The load with web readers shows no difference either. Measured before the fixes above.

## Not checked

Linux, a real Prometheus over hours, the page of the journal on a phone.
