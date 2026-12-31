# Refactoring review: plan

What holds for all four reviews is [at the end](#all-four-reviews).

**Question:** where does the structure make a change harder or riskier than it needs to be? Above all: duplicated code, large modules, and other code smells. The [last review](../2026-12-11-package-split/refactoring-review.md) led to the package split of 2026-12-11.

**Rank:** by what it costs. High: a rule is in several places and they already differ, or most changes in an area have to touch it. Medium: it slows down changes that are planned. Low: untidy, but at rest. The history counts, not the size alone: a large file that nobody changes is low.

## Where to begin

Counted at `f0375395`, before drop-gnupg, lines without tests. To be counted again at the start.

| Module | Lines | Why |
|---|---:|---|
| `cmd/gonn` | 10,162 in 95 files | Commands, control socket and wiring in one package. Does domain logic live here again? |
| `internal/admission` | 5,757 | Filing, control messages and spam in one package; `control_message.go` has 989 |
| `internal/readerapi`, `internal/management`, `internal/adminapi` | 4,724, 4,032, 4,012 | Three JSON interfaces: how much of login, errors, limits and paging is there three times? |
| `internal/storage` | 4,078 | Grew with maintenance in the browser |
| `internal/headerfollow/headerfollow.go` | 1,343 in one file | The largest Go file |
| `web/readers/src/logic/app.ts` | 2,494 in one file | The largest file of all |

## What to look for

| Smell | How |
|---|---|
| **Duplicate code** | `dupl` for Go and `jscpd` for `web/`, at a threshold that leaves a list one can read. Then by hand what no tool finds: the same rule written twice in different words, such as in a command and in the browser, or in Go and TypeScript |
| **Large modules** | Size of files, functions, structs and interfaces, together with how often `git log` shows them changed. The question is not how to cut, but which second responsibility is inside |
| **Shallow modules** | Packages whose interface is nearly as large as what they do, and functions that only pass on |
| **Tangled modules** | Imports against [ADR 0001](../2026-12-11-package-split/adr/0001-package-layering.md) and `tests/layering_test.go`; files that always change together although they are in different packages |
| **Hard conditions and long parameter lists** | `gocyclo` or `gocognit`; flags that switch what a function does |
| **Shared state** | What a mutex guards, and whether it still guards one thing |
| **Dead code** | `staticcheck` and `deadcode`, exported names that nobody uses, compatibility with stores that never existed outside |
| **Names** | One thing with several names, or one name for several things, in code, commands and handbook |

Duplicates are not wrong by themselves. Two pieces that look the same but change for different reasons stay apart, and the review says so.

The proposals use the terms of the skill `codebase-design`: module, interface, depth, seam. A large module gets a proposal for its seams, and for the two or three largest, two designs to choose from.

## Out of scope

- Any change of behaviour, of the JSON interfaces `v1`, of `site.yaml` or of the formats on disk. Bugs found on the way go to the security review or are reported.
- Style that `gofmt` and `go vet` accept.
- Speed, except that a proposal on the path of an article names the load check it needs.
- Duplicate code in tests. That is for the [test review](../2026-12-30-test-review/plan.md).

## Done when

- Every package and `web/` has been measured, and the numbers are in `findings.md`.
- Each module in the table above has a finding or a reason why it is good as it is.
- Each proposal says which tests hold the behaviour during the change. If none do, or if they would break with it, it says so. The test review gets the list.

## All four reviews

Four reviews of the whole code ran side by side: [security](../2026-12-30-security-review/plan.md), refactoring, [monitoring](../2026-12-30-monitoring-review/plan.md) and [tests](../2026-12-30-test-review/plan.md).

- **Start:** 2026-12-30, at `e597fcd7`, when the epic [drop-gnupg](../2026-12-30-drop-gnupg/) was in `main`. All four look at that commit.
- **The work runs one after the other:** security, since gonn is in use; refactoring; monitoring, since counting is less work once the three JSON interfaces share more code; tests last, since the others move them.
- **From findings to tickets:** a review writes `findings.md` and changes no code. Each finding gets a decision, *do*, *later* or *no*, with the reason. What is picked becomes `user-stories.md`, then `tickets.md`.
- **A finding has** an ID (`S-`, `R-`, `M-`, and `Q-` for tests), a rank by the measure of its review, the place, the evidence, the consequence, a proposal with its size (small, medium or large), and the decision. "Confirmed" means that it was shown, "suspected" that it was only read.
- Somebody who did not write a finding tries to refute it first. What does not hold is left out.
- `findings.md` also says what is good as it is, and what was not looked at.
