# Fixes after the code review

## Behaviour

1. **Sessions of a legacy peer** (`internal/nntp/logins.go`, `legacy.go`). All sessions of one peer together get a quarter of `GONN_MAX_SESSIONS`, at least one. The next gets the greeting `400 Too many connections of this peer`, logged as other refusals are. The place is given back when the session ends, and by `STARTTLS` and `MODE READER`. Sessions of a paused peer count as waiting for a login as well, and keep the login deadline from their start when they leave.
2. **Outbound dial.** `peers.LookupName` adds the final dot, for `legacyaddr` and for `LegacyOutbound.DialAddress`. Output and the log have the name as it was given, also in lookup errors.
3. **A set address wins** over another peer's name. The warning names the peers and the one that keeps the address. Between names nothing changed.
4. **More than 32 addresses** in an answer are a failed lookup. IPv4 and IPv6 are two answers, so each has its own count.
5. **One rule for addresses that no peer can have:** `peers.UnusableLegacyAddress`. New for entries are multicast, link-local and broadcast.
6. **The zone** of an outbound address may have letters, digits, `.`, `-` and `_`.

## Tests

- 7 and 8 run in synctest bubbles. A pause or removal during a pipelined `TAKETHIS` with `MODE READER` behind it ends the session after the article is in.
- 9: `500` counts only for a word that the state does not allow. 10: the pipe has a deadline. 11: the daemon test uses addresses only.
- Seen to fail on broken code: no new login deadline, no `drainPipeline`, no TLS guard, a place not given back (by leaving, by ending), paused sessions not counted, a command missing from its table.

## Findings that did not hold, or only in part

- 1: a paused peer's session never had the 3 minutes of idle time, but the login deadline. It did pass by the limits.
- 13: `kindOf` was built on `isLegacy` already.
- 5: loopback entries are refused today, by the code and by US-01. That stays. The outbound host may still be a loopback address. The daemon test connects to loopback from another address of the host.

## Not covered

- No test shows that the outbound dial uses `DialAddress`: that needs search domains on the host. `TestDialAddress` checks the name, and another test the error text.
- `TAKETHIS` in progress when its peer is paused: the article is stored, but the connection closes before the `239`. It is so for peers with a login too, and was before.
- The outbound address of a peer with a login still takes control characters other than white space, in the host and its zone.

## Evidence

- `go test -race` for `peers`, `legacyaddr`, `outbound`, `peerflow`, `management`, `nntp` and `cmd/gonn`: ok, in 4 minutes.
- `gofmt -l`, `go vet ./...`: nothing. `make check`: exit 0.
