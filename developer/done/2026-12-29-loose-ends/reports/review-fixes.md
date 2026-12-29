# Review fixes: a strict internal/docsource

The review of T-04 found log calls and replies that `internal/docsource` passed over in silence. It no longer works out what an expression can be. It has a rule for how gonn writes a log call and a reply, and everything else fails with file, line and how to write it. The comments of `Source.Messages` and `Source.Replies` have the rules, and the package comment says what is not seen.

## The rules in short

- **Log calls:** a function of `log/slog` is called where it logs, never used as a value or behind an interface. The text is a constant. The fields are in the call. A logger with fields stays in a new variable of its function.
- **Two short cuts:** a level or a group of fields can come from a function of this module that returns only constants.
- **The list:** six calls are on a list in `docs_test.go`, each for one call: the two lines with all settings, `admission state changed`, the two lines of an applied control message, and the errors of Pebble.
- **Replies:** a function with the parameters `code` and `text` makes or sends a reply, and its callers give a constant code. Eleven functions, named in the test in `internal/nntp`, may use the fields of a reply or a connection.

## Changes in the code

- Three log calls are written out for each text, one level has a function of its own, and one text is a constant. The log lines are the same.
- `internal/nntp` writes every reply with `nntpReply.write`, and the lines after it through `block`. The refusals of a connection are replies now, and no longer texts. What goes over the connection is the same, but the first line of `CAPABILITIES` and its list are two writes now, as with all other lists.
- The comment above `docStates` says that `501 … takes no arguments` and `503 … not permitted on …` match any command.

## Size

| | Before | After |
|---|---|---|
| The reader (without tests) | 1180 | 597 |
| All of `internal/docsource` | 1529 | 1116 |

The reader is half its size, not a third. What is left is loading (about 70 lines), one check for each form of the review, and the comments with the rules. The tests and testdata grew by 170 lines.

## Not covered

- Nothing checks that the list is right about levels and fields. A new field in `logApplied` or `Tracker.change` has to be added there by hand.
- A line written into a block after a reply is not compared, unless it is a constant that begins as a reply does. The eleven functions are trusted with the connection.
- A text that is wholly known at run time reads as `…`. It fails only if the page has no row with that code and a placeholder.

## Evidence

- `testdata/badmessages` and `testdata/badreplies` have a line for each form of the review and some more, each with the error it must give. An error without such a comment fails too.
- Each of the 18 checks was switched off once, and the tests failed each time.
- In the code of gonn, `warn := slog.Warn`, a logger behind an interface, a new message, `s.conn.Write([]byte("499 x"))` and a new reply each made the tests of the docs fail. So did a changed row in each page.
- `gofmt -l` prints nothing, `go vet ./...` and `make check` pass.
