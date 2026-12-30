# 0002 · The web runs the actions of the commands

Status: accepted, 2026-12-30, with the [stories](../user-stories.md), which the operator approved in advance.

## Context

A command sends a `control.Request` (an action and its arguments) through the control socket. The daemon runs it in `respond`, which takes the locks that the action needs: the hold on posts, the daemon's mutex, or those of a subsystem. About 80 actions exist, and most answer with text.

## Decision

1. **`internal/adminapi` has one typed JSON call for each thing the app can do.** It translates the call to a control action and gives it to a function of the daemon, which runs it as `respond` does. It has no logic about groups, peers or accounts of its own, and takes no locks of the daemon. What no command shows, such as the list of what needs attention and the history of metrics, comes from functions of the daemon instead.
2. **There is no call that takes the name of an action.** What the web can do is the list of its calls.
3. **Where the app needs data and an action gives text, the action becomes a structured one,** and its command gains `--output json`. The app never parses text.
4. **A refusal of the daemon reaches the user in the words of the command**, with status `422`.
5. **The interface is private to the app.** It is in the same binary, below `/admin/api/`, has no version and promises nothing to others. Programs use the commands with `--output json`. Each request names the build of the app, and gonn answers an old one with `409` and `reload`.

## Consequences

- A check or a lock is written once. A fault in a command and in the page is the same fault.
- `adminapi` is in the layer of `readerapi` and passes the JSON of structured replies on as it is, but for read-only accounts, which get only the fields named for them. So it needs no types of `internal/management`, which is above it.
- The app itself is at `/admin/v1/`, as [the rule for apps](../../done/2026-12-17-web-versions-and-handbooks/adr/0001-versions-of-interfaces-and-apps.md) wants. That rule also gives each interface a version. This one has none, because nobody else may rely on it.
- `internal/apirecord` and the rule in `AGENTS.md` on versions are about `/peers/api/v1/` and `/readers/api/v1/`, and do not cover this interface. `AGENTS.md` gets a line that says so.
- A change goes on if the browser goes away, as with the commands.
- Two people can change the same thing. A form sends what it showed, and gonn refuses if that is no longer true. Between that check and the change, a command can still get in. The time is short, and the journal shows both.

- **Two calls of stage 2 know something about peers and accounts,** as exceptions to point 1. Neither decides whether a change is allowed: that stays with the actions.
  - The names in `Path` of a peer. The commands set them only together with a feed, and there are four kinds of feed. The page has one form for them, so `setPathIdentities` picks the action of a feed that the peer has. An action of its own would be one that no command uses.
  - The list of readers. `user.list` gives all of them, as the command prints them, and `findReaders` filters them and cuts them into pages. A site has few readers compared with groups, so the daemon needs no search for them, as it has for groups in `group.find`.

## Not chosen

- **An interface for everybody, with a version:** each field would be a promise, for programs that nobody asked for.
- **Calling the subsystems directly:** a second set of locks, checks and texts.
