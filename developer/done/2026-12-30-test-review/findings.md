# Test review: findings

Reviewed on 2026-12-30 at `e597fcd7`, by the [plan](plan.md). This is the list with the decisions. The details are in the reports: [counting and reading](reports/reading.md), [refactorings and mutation testing](reports/trials.md), and the [cross-check](../2026-12-30-refactoring-review/reports/cross-check.md#tests) by somebody else, whose ranks are used here. The cross-check covers Q-01 to Q-16. Q-17 to Q-22 come from the trials and were not checked by a second person.

**The operator approved the choice in advance (2026-12-30), so the decisions are Claude's and can be changed until the work starts.**

**In short:** the suite is good. Most tests go through what a caller sees, time is fake almost everywhere, and there is no mock library. The trials found no fault in gonn. They did find important rules that no test would miss.

| ID | Finding | Rank | Size | Decision |
|---|---|---|---|---|
| Q-01 | The formats on disk are checked only against the code's own constants | high | small | **do, before the refactoring epic** |
| Q-02 | Nothing runs the start file of the newsreader | high | small to medium | **do**, newsreader only |
| Q-03 | A lost race is reported as a skip | medium | small to medium | **do** |
| Q-04 | The good hashes for signatures come from the table under test | high | small | **do** for `pgpcontrol`; the two other places were refuted |
| Q-05 | The tests of `cmd/gonn` build half a daemon | medium | medium | **when touched**, in part with R-02 of the [refactoring review](../2026-12-30-refactoring-review/findings.md) |
| Q-06 | Tests look at private state where an answer exists | low | small each | **when touched** |
| Q-07 | Tests are tied to names in the source | medium | small, medium | **do** both: the actions in T-05 of the refactoring epic, the stack dump here |
| Q-08 | Short real sleeps and tight limits | medium | small each | **do** `tests/full_disk_test.go:234`; the rest **when touched** |
| Q-09 | Input from the network without a fuzz test | medium | small | **do**, in the security epic: the fuzz tests are written |
| Q-10 | Conditions of many parts with one dump as the message | low | small each | **when touched** |
| Q-11 | Long daemon tests with several behaviours | low | small each | **no**: each daemon costs time |
| Q-12 | The same helpers in several packages | low | small | **when touched** |
| Q-13 | Names that say something else | low | small | **do** the one that is wrong; the rest **when touched** |
| Q-14 | Tests wait out real lockouts | low | - | **no**: they run beside longer ones |
| Q-15 | Web tests choose elements by CSS class | low | - | **no**; the page of rules covers new tests |
| Q-16 | `TestWebStorage` fails now and then | medium | small | **do** |
| Q-17 | The check of Message-IDs has no test of its own (T-1 in the report) | high | small | **do** |
| Q-18 | Cancel locks and keys are hardly tested, and one test claims more than it checks (T-2) | high | small | **do** |
| Q-19 | Two limits that keep a login name from causing a panic are untested (T-3) | high | small | **do** |
| Q-20 | Rules for posts that nobody checks (T-4) | high | small | **do** |
| Q-21 | Error paths of the peer queue are unproven (T-7) | low | small | **do**, together with the others |
| Q-22 | Mutation testing is worth a target (T-8) | low | small | **do**, by hand only |

T-5 in the report of the trials is the second half of Q-07. T-6 is Q-05 and Q-06 seen from the other side.

## Do the tests stay valid?

Mostly. Of 16 refactorings in five packages, 7 broke nothing in the package. The other 9 stopped the tests from compiling, because these use unexported names. The repair took 1 to 7 lines in most cases, and then every test passed. **No test of a package failed although behaviour was the same.** One daemon test did, see Q-07.

So there is no campaign against tests inside a package. They are repaired when touched.

## Can the tests fail?

| Package | Statements covered | Mutants killed |
|---|---|---|
| `peerflow` | 90% | 98% |
| `peerqueue` | 95% | 95% |
| `loginguard` | 98% | 87% |
| `article` | 89% | 73% |
| `withdrawal` | 43% | 61%, with the uncovered ones 29% |

Coverage did not show where the gaps are. Of 99 mutants that lived, 18 change nothing, 80 lack a test, and 1 meets a test that asserts nothing useful.

## What was picked, and why

**Q-01.** Confirmed by three changes: other magic strings in `spool`, other key prefixes in `articles`, two fields swapped in a line of the queue. All tests that look at the formats stayed green. After such an update, a site could not read its articles.

- **A decision:** [chapter 16](../../../docs/handbook/16-upgrading.md) says that the stores hold the version of their format. For gonn's own rows in the article store, and for the queues, that is not so. Decided: correct the sentence and keep files of v0.10.0 as fixtures. A version number comes with the first change of these formats; a store without one is then the first version. The fixture test fails at that moment and says so.

**Q-02.** Confirmed: no key arrives, no draft is saved, nobody is asked before leaving, and all 1,246 web tests pass. The start file of the admin app only connects parts, so it is left.

**Q-07, second half.** The cross-check said no, since only one test does it. The trials then showed the price: a renamed function made it wait 30 s and fail with a message that reads like a deadlock. The refactoring review plans to move code in `internal/storage`, and Q-03 moves tests of the same package anyway.

**Q-17 to Q-20.** These decide who may withdraw an article, which IDs and posts are taken, and whether a stranger's login name can cause a panic. The code is right in all these cases today. About 210 lines of tables were tried and take no measurable time: `article` goes from 73% to 93%, `withdrawal` to 100%.

**Q-22.** 6 to 47 s for a package. No threshold and not in `make check`: about every fifth survivor changes nothing.

## Not looked at

- The ten packages with the worst counts were to be read in full. They were read in part; the [report](reports/reading.md#what-was-read) lists what.
- Mutation testing of other packages. Next would be `pgpcontrol`, `password`, `nntpwire`, `checkgroups` and `admission`.
- "Caught by nobody" rests on the packages that use the code and on daemon tests chosen by name, not on all of `tests/`.
- Refactorings across packages or in `web/`, the race detector, Linux, the load tests and the conformance suite.
