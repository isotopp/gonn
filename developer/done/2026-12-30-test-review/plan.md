# Test review: plan

What holds for all four reviews is in the [plan of the refactoring review](../2026-12-30-refactoring-review/plan.md#all-four-reviews).

**Question:** are these good tests? The measure is *Growing Object-Oriented Software, Guided by Tests* (Freeman and Pryce), GOOS for short. The [last review](../2026-12-13-test-review/test-review.md) asked mostly about speed and gaps. This one asks what the tests are worth.

**The main measure:** a test fails when behaviour breaks, and only then. **It stays valid under a refactoring.** It says what a caller gets, not how the code comes to it, and it does not merely give back what the test put in.

**Rank:** High: a test that passes although the behaviour is broken, or important behaviour without a test. Medium: tests that break under a refactoring, or fail now and then. Low: hard to read, slow, or there twice.

## Where we stand

Counted at `f0375395`, before drop-gnupg. To be counted again at the start.

- 570 test files with about 110,600 lines, against 85,600 lines of code; about 2,150 tests, fuzz targets and benchmarks.
- **366 files are in the package they test and can reach its inside; 204 are outside it.** The first group is where to look first. Being inside is only a hint, not a fault.
- 190 lines with `time.Sleep`. Many may be in loops that wait for a condition.
- `make test` takes about 25 s.

## What to look for

| Question | Bad sign |
|---|---|
| **Behaviour or inside?** | Unexported functions and fields, the order or number of internal calls, SQL on a store that has an interface for it |
| **Can it fail?** | The expected value is computed as the code does it, or is the input again; an error that nobody looks at; a stand-in that tests itself |
| **Only what matters?** | Whole texts, structs or log lines compared where one field is meant. GOOS: say exactly what should happen, and no more |
| **Stand-ins in the right place?** | GOOS: stand-ins for roles at the edge of an object, and only for types that are ours. A foreign library gets a thin adapter, tested against the real thing. Many stand-ins, or stand-ins that return stand-ins, speak against the design |
| **Does it read as a sentence?** | A name that repeats the function, long preparation that hides the one thing that differs, several behaviours in one test. GOOS: builders for test data |
| **Does a failure explain itself?** | `got false, want true` |
| **Right level?** | An end-to-end test for each story, then tests of units. Cases in `tests/` that a package could show; stories that have only unit tests |
| **Reliable?** | Waiting for a time instead of a condition, order, shared state. The flaky test in [future work](../../future-work.md#later) |

**Listen to the tests.** What is hard to test is often built wrong. GOOS takes that as a hint about the code, so such findings also go to the [refactoring review](../2026-12-30-refactoring-review/plan.md).

## How

1. **Count** over all tests: inside or outside, stand-ins, sleeps, run time of each test, duplicates.
2. **Read a sample** of every package, at least five tests or all if there are fewer, and everything in the ten packages where the counts look worst. `findings.md` says what was read.
3. **Try it, do not guess:**
   - *Do they stay valid?* In about five packages, a refactoring that keeps the behaviour, in a worktree that is thrown away. Each test that breaks is a finding.
   - *Do they fail?* [Mutation testing](https://github.com/go-gremlins/gremlins) on `internal/peerflow`, as [future work](../../future-work.md#later) has it, and on two or three more packages, among them one with high coverage. Mutants that live show tests that check nothing.
4. **Web:** the same questions for the tests in `web/`, by a sample.

Findings are patterns, with the places and one example of before and after. They are not a list of 2,000 tests.

## Out of scope

- A number for coverage as a goal. A named gap is better than a slow suite.
- Rewriting tests that are good enough, only for the sake of the book. A test that is inside a package but would survive a refactoring stays.
- A library for assertions or mocks. gonn has none, and a finding would have to show that it needs one.

## Done when

- Every package has been counted and sampled, and the trials of step 3 have results.
- Each pattern has its number of places and a proposal how to go on: repair all, repair when touched, or leave.
- The proposals together do not make `make test` slower.
- A page of rules for new tests is proposed, short enough for `AGENTS.md` or a file that it links.
