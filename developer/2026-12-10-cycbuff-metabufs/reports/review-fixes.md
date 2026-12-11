# Review fixes · cycbuff-metabufs

Branch `metabuf/review-fixes`, based on `fe2b203` (T-04, T-08 and T-11 merged).

## What was fixed

1. **Retired members' overwrites raise the horizon** (`af9ad64`). A retired member receives no writes, so a record it reports overwritten was overwritten while it was still active. Before this fix, expiry and the wrap sweep cleared such references without raising the ring horizon. Both now clear them through `clearOverwritten`, and the wrap sweep sweeps retired buffers too. Clears for withdrawal, drain, the posting cutoff or the horizon itself still never raise the horizon. README, ADR and user stories updated.

2. **A removed metabuf forgets its turn and horizon** (`f03d8f4`). `publishStorage` calls the new `forgetRemovedMetabufs` for every metabuf that the running configuration has and the synced one does not. That calls `metabufRotation.forget`, which deletes the `metabuf_state` row (`DeleteMetabufState` now has a production caller) and resets the in-memory turn under the turn lock. This runs after `placeAdded` and before the configuration is published. A removed metabuf has no members, so losing its state to a failed publish costs nothing, and no orphan row can survive a crash after the publish. A metabuf added again under the same name starts with a fresh turn in its new member and horizon 0. Test: `TestRemovedMetabufStartsAfreshWhenAddedAgain`. Before the fix it failed with `horizon: 18`. README updated.

3. **Lock order documented** (`34bf9e2`). The `metabufRotation` doc now gives the full order: control mutex (`controlServer.mu`), turn lock (`metabufTurn.mu`), buffer gate (`storageBuffer.writers`), spool writer. It names the paths that take turn locks under the control mutex (`placeAdded` and `forget` during sync, `leave` from `retireBuffer`) and notes that `retireBuffer` releases the gate before `leave`. It also says that `metabufRotation.mu` only guards the `turns` map. The `metabufTurn` doc says its fields are guarded by its own `mu`.

4. **One rule for the current member** (`304a0c0`). The new `activeStorage.recoveredMember` is read-only and serves both `metabufRotation.load` and `controlServer.currentMember` (stats). Stats still reads only the recorded row and takes no turn lock. While unifying them I found that the two disagreed for a recorded member that has left the rotation:
   - stats (by T-11's design) and a running rotation's `current()` chose `memberAfter`;
   - `load` after a restart chose the first active member.

   So a crash between publishing a retirement and `leave` recording the switch moved writing to the first member, not the successor that retirement promises. That overwrote the first member's oldest articles early. The unified rule follows retirement: such a record hands off to the next active member. A missing row, or an invalid turn end for an active member, still starts over with the first active member. The new restart scenario "state naming a member retired before the switch was recorded" failed before the fix (filed at `small#4`, lost article 0) and passes after it. README and ADR recovery wording updated. The load warning now names the member it switches to.

5. **Typed removal readiness, one query** (`ffb6a8f`). `removalReadiness{retired bool; references int64}` comes from one `CountBufferReferences`, and only for a retired buffer. It has `ready()`, `String()` (the reason) and `refusal(name)` (the error). It replaces the string sentinel `notRetired`, `removalBlocker` and `refuseRemoval`. It is used by `removeBuffer`, `autoRemoveBuffer` (no duplicated "retire before removing" message any more), `removeIfReady`/`cleanupBuffers`/`removeMarkedBuffers`, `buffer list` readiness and the stats `ready for removal` line. `HasBufferReferences` lost its last caller and was removed; its one test use in `internal/metadata/migration_test.go` now checks the count. User-visible messages are unchanged.

6. **Small cleanups** (`d0bedc1`). `keep retention` → `limits`; `clearBodyReferences`' `also` → `inSameTx`, now documented. `storageLayout.metabufs` removed: it was only used inside `compileStorage`, which still validates the metabufs and passes them to rule compilation. `retireBuffer` uses `activeStorage.metabufOf`, which moved from `ring_horizon.go` to `storage_sequential.go` next to `activeMembers`/`memberAfter`. `markBufferRetired`/`markBufferAutoRemove` share `changeBufferSettings`, and both names stay because `publishBufferChange` takes them as change functions.

## Item 7: T-10 refresher, no bug found

`countStorageReferences` reads `s.storage.active` under the control mutex on every tick and counts every buffer in that snapshot. A buffer added by `storage sync` is in `active.buffers` from the publish on, so the next tick counts it. If a count fails, that buffer keeps its previous cached value (none for a new buffer, so `pending`) and is tried again on every later tick, so one failure does not make it pending forever. The metabuf total reads `pending` exactly while any member's count does.

Evidence:
- A throwaway probe test (not committed) ran a ring fixture with `GONN_STORAGE_METRICS_INTERVAL=200ms`, added `fresh` to `ring` with `buffer add --metabuf ring` and `storage sync`, and read stats. Right after the sync, `storage fresh articles` and `storage metabuf ring articles` both read `pending`. Within the next interval they became `0` and `4`. The probe passed.
- The existing `TestStatsDescribeEmptyAndRetiredCycbuffs` adds a buffer via sync on a running daemon and waits for its count. It passes.

The manual observation fits the default 1 minute interval: the counts stay `pending` for up to one interval after the sync. A likely cause is a daemon started without the environment variable, so it ran at 1m; the daemon logs `storage-metrics-interval` at start. No code change was made.

## Deferred

- **Three paging loops over `BufferReferencesAfter`** (expiry's `expireBuffer`, the wrap sweep, the drain/horizon paths). They are similar but differ in bounds, locking and what they clear. Merging them is a larger refactor with risk to the expiry paths, outside the scope of these review fixes.
- **Consolidating the removal paths** (`removeBuffer`, `autoRemoveBuffer`, `removeIfReady`). They now share the readiness check and `deleteBuffer`, but still each find the buffer, check `syncing` and take the gate themselves. Folding them further changes command flow and errors, so it was left alone.
- **Re-adding a metabuf in the same draft that removes it.** `metabuf remove` followed by `metabuf add` of the same name before one sync never shows a removal to the sync, so the old state is kept. The name exists throughout, so this is arguably correct, but it differs from removing and re-adding across two syncs.

## Checks

- `go vet ./...`: clean.
- `go test -count=1 ./...`: all packages pass (`gonn` in about 104 s).
- The race suite was not run, as instructed. The orchestrator runs it after merging.
