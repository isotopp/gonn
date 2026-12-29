# Fixes after the code review

All findings held, and all are fixed. Two only in part, see "Not solved".

## Behaviour

- **Texts of strangers**: a `newgroup` or `rmgroup` with a name of more than 497 bytes is not valid (`groups.MaxNameBytes`). `Sender` or `From` is cut to 512 bytes. The scope and the serial of a `checkgroups` had no limit either, and now count towards `GONN_MAX_PENDING_CHECKGROUPS_BYTES`.
- **Proposals**: at most 9,000 of the 10,000 places (`MaxProposals`), in a heap of their own. A new proposal always gets in, and the smallest of the older ones goes. If the new one could go itself, 9,000 invented groups with 4 articles would keep every new group out.
- **Junk list**: the start and `reload` dismiss the `newgroup` messages for its groups (`useJunkList`), after the groups lock is free. A failure is a warning.
- **`--as-subscription`** names a carried group only if an exclusion in the line covers it.
- **Review**: `h` asks first if it is not the default, and says how many of the proposals it covers.
- **Statistics**: `CountProposals` reads an atomic copy of the catalogue, not `State()`.
- **A full review list** costs a refused `newgroup` one read (13 µs with 10,000 entries) and no write.
- **Creating**: the groups are chosen without the groups lock. `checkChosen` looks at them again under it: carried, junk list, key, `newgroup`, approval, and for `--like` also new proposals in the hierarchy. After a change it chooses again, at most five times, so a question that no longer fits is refused as before.

## Tidying and tests

- One `dialog` reads all answers on a terminal. So for every confirmation, `y` and Ctrl-D without Return is now no answer, and an interrupt ends the question.
- `everyMinute`, `NoRoomForJunk`, the type `uncarried`, `articletext.SafeLine`, `groups.MaxUnknown`; the comments named in the review.
- `TestManyNamesAreFast` is a benchmark, the poll has an end, `junk` has its own error in the test, and two fixtures are shared.

## Not solved

- With 50,000 carried groups, creating one still holds the groups lock for about 0.5 s, as every `group add` does: writing `groups.yaml` takes that long. The view that is now outside took 0.1 to 0.26 s.
- `gonn stats` and `/metrics` still take the daemon's mutex for a moment, for the listeners and peers. `reload` holds that throughout, also while it waits for the groups lock. That was so before this epic.
- The file `internal/headerfile/block.go` has a 497 of its own, which I left.

## Evidence

- New tests failed before the fix where I ran them first: the subscription, the dismissal by `reload` and start, the full list. The others were written with the fix.
- `go test -race` for the nine packages changed: passed. `make check`, once: exit 0.
- `make load CONNS=4 RANDOM_IDS=1 UNKNOWN=1 GROUPS=200000 ARTICLES=100000`, four runs each, taking turns. CPU seconds before: 7.2, 7.1, 7.0, 7.0. After: 7.0, 7.0, 7.0, 7.1. No loss.
- `BenchmarkCountNewProposals`: 1.1 µs for each article when all places for proposals are taken.
