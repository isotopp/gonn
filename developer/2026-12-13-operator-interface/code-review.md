# Code review: operator interface

Reviewed 2026-12-14: `git diff --merge-base 0ce277f` on `epic/operator-interface`, after all sixteen tickets merged. `0ce277f` is `main` as last merged into the epic, so the diff holds this epic's changes only, not the test review's. Two reviews ran apart: one against the repository's conventions and a smell baseline (the repository has no written coding standard), one against `user-stories.md`, `tickets.md` and the ticket reports.

## Standards

No breach of a written rule: every new daemon test is parallel and uses `setDaemonEnv`, and commit subjects follow the repository's form.

| Finding | Resolution |
|---|---|
| New comments say *cycbuff* for the concept, against the glossary's rule that the word is kept for the file and its format (`storage/metrics.go`, `management/stats.go`, `site/site.go`, a storage test) | Fixed: they say *buffer*. Identifiers, the store label `cycbuff:<name>` and comments about the file stay. |
| `prepareSite`'s comment in `cmd/gonn/reload.go` overran the usual wrap | Fixed |
| Three management tests were still named after the removed `CountersText` | Fixed: renamed after `Counters` |
| Repeated switches: five type switches in `site/table.go` over the same field and place types; three switches on the control action in `cmd/gonn/control.go`, with `handleStructured` taking the mutex for two actions itself | Not changed. The switches are tested and each has a default that fails loudly but `store`; a typed place interface is a refactor for a later epic. |
| Precedence coded twice, in `Setting.resolve` and `Setting.source` | Not changed; `TestTheSourceOfEachSetting…` and the precedence tests pin both to the same answer. |
| `syncDir` in `management/peers.go` repeats `syncDirectory` in `storage` | Not changed; two short functions in packages that do not depend on each other. |
| `flags, env` travel together through the settings functions | Not changed; noted for a later refactor. |
| `control.Call` only wraps `Exchange` and only its package test calls it | Kept: it is the text-only form main's control package introduced. |
| `UnreachableError.Step` is a string used as sentence glue | Kept: two values, both in one package. |
| Kept settings are joined with `,` in the log and `, ` in the output | Kept: a log attribute and a sentence. |

## Spec

| Finding | Resolution |
|---|---|
| `group apply` asked on `/dev/tty` even when its lines came from a pipe (T-13's own decision), against US-08 "When standard input is not a terminal, the command goes ahead without asking, so scripts keep working" and T-13's criterion "ask when standard input is a terminal" | Fixed: it asks only when standard input is a terminal, and then on `/dev/tty`, after the last line. Help text, `cli.md` and the handbook's groups chapter follow. |
| `peer remove`: a queue discard that failed partway, or a failed move after it, published the old registry again, so the peer looked unremoved with its work partly gone; the comment promised more than the code did | Fixed: a failed discard no longer stops the removal; the directory moves aside with what is left of the queue, and the error says so. When the worker does not stop or the move fails, the peer is registered again and the error says its sessions have ended. No test reaches the discard failure: there is no fault hook for it. |
| `peer remove` worker-stop timeout leaves sessions ended | Acceptable: the dispatcher attaches a new worker and logins work again; the error now says the sessions ended. |
| Comments in `storage-proposed.yaml` do not survive `storage sync` | Acceptable, as T-03 decided; the handbook's configuration chapter says so. |
| An empty `GONN_SYNC_INTERVAL` is an error | Acceptable: it was before this epic, and `environment.md` says an empty variable counts as set. `GONN_SITE` differs on purpose: empty there is unset. |
| Go comments still say *cycbuff* (about 100) | Acceptable outside the epic's own new comments: T-11 covers help, log and error text. |
| Scope beyond the text: the log key `cycbuff=` became `buffer=`; `storage buffer remove --automatic` asks too; `config set` refuses restart-only keys | Kept. The log key change is listed in the handbook's upgrading chapter; the other two follow from US-08 and decision 2. |
| US-02: the sources are in a second startup line, `settings sources`, not in the runtime-settings line | Kept, as T-07 decided: one line per purpose, and `config show --sources` gives the same. |

## Verification

`make check` on the merged result, after the fixes. `make test-race` passed on `7f53892`, before T-16 and these fixes; neither changes concurrency.
