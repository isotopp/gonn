# Code review: cycbuff metabufs

Final review of the epic on the integration branch `claude/cycbuff-metabuf-design-b4bba5`, from the starting commit `a7c00d4` to `d4f711b` (all eleven tickets merged), done on 2026-12-11 with the two-axis `code-review` skill. Two reviewers worked in fresh contexts: one against the project's standards, one against the user stories, the ADR and the tickets. The fixes are on the branch as the merge `b362e10`; details are in `reports/review-fixes.md`.

## Standards

No hard violations of documented standards. The new `GONN_STORAGE_METRICS_INTERVAL` setting is logged at startup and documented, errors are wrapped with context, and comments explain why. No lock-order or concurrency bug was found.

| Finding | Kind | Resolution |
|---|---|---|
| The lock order documented in `storage_sequential.go` leaves out the control mutex, which `retireBuffer` and `placeAdded` take before the turn lock. `metabufTurn`'s "under mu" is ambiguous. | Judgement call | Fixed: the full order (control mutex, turn lock, buffer gate, spool writer) is documented, with the paths that take each, and the doc names which `mu` guards what. |
| `controlServer.currentMember` re-implements the rotation's recovery rule (Feature Envy; drift risk). | Smell | Fixed: one read-only `activeStorage.recoveredMember` serves recovery and `stats`. This exposed a real disagreement, below. |
| `removalBlocker` returns a string with a `notRetired` sentinel, calls `HasBufferReferences` and then `CountBufferReferences`, and its message is duplicated in `autoRemoveBuffer` (Primitive Obsession, duplication). | Smell | Fixed: a typed `removalReadiness{retired, references}` with one count query, used by every removal path, `buffer list` and `stats`. `HasBufferReferences` lost its last caller and was removed. |
| Mysterious names: the `keep` retention parameter decides what expires; `also func(*sql.Tx) error`. | Smell | Fixed: renamed `limits` and `inSameTx`. |
| `storageLayout.metabufs` is filled in but never read (Speculative Generality). | Smell | Fixed: removed. |
| `retireBuffer` searches the metabufs itself instead of calling `metabufOf`, which lives apart from its siblings. | Smell | Fixed: it calls `metabufOf`, which moved to `storage_sequential.go`. |
| `markBufferRetired` and `markBufferAutoRemove` differ only in the field they set. | Smell | Fixed: they share `changeBufferSettings`. |
| Three near-identical paging loops over `BufferReferencesAfter`; the removal paths repeat find, sync check and gate. | Smell | Deferred. The loops differ in bounds, locking and what they clear; the removal paths differ in command flow and errors. Both are refactors with risk to expiry and removal, outside a review fix. |
| "Has an active member" is checked in four places; `metabuf == ""` doubles as "retired". | Smell | Left as is: each check runs on a different representation (staged config, compiled layout, rotation). The empty metabuf name no longer stands for "retired" in expiry after the horizon fix below. |
| `countStorageReferences` keeps stale cache entries for removed cycbuffs after a failed count; `addBuffer`'s `append(args, "")` can write into the caller's slice. | Minor | Left as is: harmless, as the reviewer noted. |

## Spec

No blocking gaps. The core rules match the spec: one capacity per turn, add at the write point, switching away from a retired current member, the horizon raised only by overwrites, passive drain at horizon or cutoff, drain clearing references, and the crash-safe removal paths.

| Finding | Resolution |
|---|---|
| **The horizon missed overwrites in a member retired before the sweep reached them.** US-05: "a reader never finds an article in the retired member that is older than one the ring has already overwritten". Expiry and the sweep cleared a retired member's overwritten references without raising the horizon. | Fixed (`af9ad64`). A retired member receives no writes, so an overwritten record in it was overwritten while it was active; clearing it now raises the horizon. Clears by the horizon itself, the posting cutoff, withdrawal and drain still never raise it. |
| **A removed metabuf's turn and horizon survived.** T-07: the horizon "starts at zero for a new metabuf"; a metabuf re-added under the same name inherited the old state. | Fixed (`f03d8f4`). The sync that removes a metabuf deletes its `metabuf_state` row and resets its in-memory turn. A remove and re-add within one draft never shows the sync a removal, so it keeps the state; recorded as deferred. |
| **Restart recovery disagreed with the rotation** (found while fixing the Standards duplication). After a crash between publishing a retirement and recording the switch, recovery went back to the first member and overwrote its oldest articles early, while the running rotation and `stats` moved to the next active member. | Fixed (`304a0c0`): recovery hands off to the next active member. README and ADR wording updated. |
| A stored horizon keeps applying after the last active member is retired; T-08 said the cutoff alone applies then. | Kept, as decided during T-08 following the ADR: the horizon records only overwrites that happened. `tickets.md` now states the decision. |
| US-08 "takes no lock that filing needs": `stats` briefly takes the control mutex and the buffer gate's shared lock. | Accepted. Both holds are short reads; neither waits on filing work. The approximate-metrics design agreed with the user rules out heavier fencing, and nothing heavier is taken. |
| Scope creep: `GONN_STORAGE_METRICS_INTERVAL`, `members:` and `horizon arrived:` stats lines, drain output listing auto-removed cycbuffs. | Kept: the interval follows the project's settings convention (default one minute, as US-08 asks) and makes the metrics testable; the extra lines and output are small and documented. |
| `demo.md` missing; `tickets.md` status stale. | Done: `demo.md` written and run; status updated. |

## Check

A suspected T-10 bug, a newly added cycbuff staying `articles: pending` past one refresh, was checked and is not a bug. The refresher reads the live configuration on every tick, and a failed count is retried. The demo run shows real counts one refresh after the last change.

## Summary

Standards: 10 findings, no hard violations; the worst was the duplicated current-member rule, which hid a recovery bug. Spec: 7 findings; the worst was the horizon missing overwrites in a just-retired member. All fixes are verified by `go vet`, `go test` and the race-built suite on the final branch.
