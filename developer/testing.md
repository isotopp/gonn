# Writing tests for gonn

A test fails when behaviour breaks, and only then.

## What to test

- **Go through what a caller sees:** the exported function, the HTTP answer, the NNTP line, the output of the command. Use a private name only for a limit or a time constant, or to register something. If you need more, the design may lack an answer: say so.
- **Write the expected value by hand,** from the RFC or from what another program made. Never take it from the table or constant under test.
- **Test both sides of a limit,** and each reason to refuse something in a case of its own, where all else is right.
- **Break the rule once.** Change the code so that a new test must fail, see it fail with a message that helps, and change the code back.
- When things are registered in a list (calls, actions, messages), one test goes through the whole list, so that a new entry is covered.
- A format on disk needs a file that a release has made, and a test that reads it. `tests/formats` has them for the buffers, the store of articles and the queues. The databases and the header files have none yet, so add one before you change those.
- Code that reads input from the network has a fuzz test that checks a property, not only that nothing panics.

## Where

- Test in the package if you can. A daemon test in `tests/` is for what needs the process: start, signals, restart, the way through all layers.
- The suite stays fast. Leave a gap and name it rather than make it slow.

## Time and order

- **Wait for a condition, not for a time.** In `tests/` that is `waitUntil`. A time limit only guards against a hang, so make it long.
- Use `testing/synctest` for code with clocks. Call `synctest.Wait` before you read what a goroutine must have done. To show that nothing happens, wait for something that comes after it, and not for a short real time. If nothing comes, say in a comment what a slow machine would hide.
- A lost race is a failure, never a skip. Make the test decide the order. Skip only for what the machine lacks.
- A test of cost counts work: rows, calls, bytes. If it must look at the clock, it fails only when it was slow several times in a row.
- In `tests/`, call `t.Parallel`. Elsewhere do so if a test is slow. Do not swap globals.

## How it reads

- The name is a sentence about behaviour, and the test checks all that it says. One behaviour for each test, or for each `t.Run` if they share a daemon.
- The message says what came and what was wanted. Compare one whole value rather than nine fields.
- Write stand-ins by hand, at the edge: disk, network, clock. No library for mocks or assertions.
- Look for a helper before you write one: `articlestest`, `submissiontest`, `keysourcetest`, `tests/wait_test.go`.

## Web

- Take answers from the examples that the Go tests make.
- Press keys and buttons as a reader does. Choose elements by label, text or role, and by class only where [`THEMING.md`](../web/readers/THEMING.md) promises the class.

## Can your tests fail?

Coverage does not tell. After you change a package that parses, checks or guards something, run `make mutate PKG=./internal/article` with your package. It changes the code in small ways and lists the changes that no test of the package noticed:

- `LIVED`: a test is missing, or the change makes no difference. Look at each one.
- `NOT COVERED`: no test runs this code.
- `TIMED OUT`: mostly an endless loop, and no gap.

The efficacy is the share that was noticed. It is no goal: do not write a test only to raise it.
