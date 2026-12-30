# Security review of stage 1

Reviewed on 2026-12-30: the code of the epic up to `6de3f4d5`, against US-01 to US-04, US-08, US-09 and ADR 0001 to 0004, by reading, with tests, and with requests to a daemon on localhost.

**Nobody gets in without a login, and a read-only account changes nothing.** The one finding of medium rank, S-1, guessing passwords without a lockout, is mended for the logins of admins ([ADR 0005](adr/0005-only-an-admin-clears-failed-logins-of-admins.md)).

| | Rank | Finding | State |
|---|---|---|---|
| [S-1](#s-1) | medium | Whoever has a reader or peer login can guess an admin password without ever being locked out | mended for admins |
| [S-2](#s-2) | low | A burst of guesses from one address goes on after the lockout | mended, `deb69c63` |
| [S-3](#s-3) | low | `GET /stats` gives a read-only account the addresses of legacy peers, and errors with paths | mended, `6ec7145f` |
| [S-4](#s-4) | low | A read-only account can take all 16 places for requests | mended, `4ce42382` |
| [N-1 to N-6](#notes) | note | | left as they are |

## Findings

<a id="s-1"></a>

### S-1: Guessing without a lockout (medium, mended for admins)

**What.** A successful login clears the failures of its address, whatever name it was for (`Counter.Succeed`, `internal/loginguard/loginguard.go`). All services share the counts. So somebody with any login of their own, such as a reader account, logs in with it now and then, and the count of their address never reaches 20. The wait for the name `kris` rises to 30 seconds, but any number of attempts can wait at the same time.

**Evidence.** One address, 130 seconds: 394 wrong passwords for `kris` at `/admin/api/session`, each checked, beside 715 logins of a reader at `/readers/api/v1/session`. There was no lockout. The script sent four a second. The limit is what four hashing slots do, and here they did about 14 a second. Without a login of their own, an address has 20 guesses, and then 15 minutes of lockout.

**What an attacker gains.** Up to about a million guesses a day against one admin account. That finds a weak password and not a long random one. Each failure is in the log, so fail2ban stops it. The same holds for the logins of readers and peers since before this epic, but none of them was worth as much.

**A mend for all logins, not taken.** `Succeed` leaves the count of the address alone if it has failures for another name. For that, an entry of an address keeps the name of its last failures, or a mark that there was more than one. This changes decision 4 of [ADR 0001 of the first security review](../done/2026-12-13-security-review/adr/0001-login-throttling-and-control-review.md), "a successful login clears both counts". The price: behind a shared address, the failures of one user are no longer cleared by the logins of the others, so such an address is locked out more often.

That ADR also says that guessing slows to one attempt in 30 seconds for each name. That is only so for attempts one after the other. Making it true for all would let a stranger hold up the real owner, so I do not propose it.

**Mend.** Only failed logins of admins stay in the count of an address until the same admin logs in. Decision 4 stays as it is for all other logins. [ADR 0005](adr/0005-only-an-admin-clears-failed-logins-of-admins.md) has the reasons. `TestOnlyTheSameAdminClearsFailedLoginsOfAdmins`, `TestALoginElsewhereDoesNotClearTheGuessesAtAnAdmin`.

<a id="s-2"></a>

### S-2: A burst goes on after the lockout (low, mended)

**What.** `Gate.Check` (`internal/weblogin/weblogin.go`) asked for the lockout when a login arrived, and not again after its wait. All that waited for a slot at that moment were still checked.

**Evidence.** 200 logins at once from one address, without an account: all 200 passwords were checked, where the lockout comes after 20.

**Mend.** The gate asks again when a login has its slot. At most three more are then being checked. `TestALockoutEndsTheWaitingLogins`. On NNTP the same order exists (`authenticate` in `internal/nntp/session.go`), but an address has at most 8 sessions without a login there, so I left it.

<a id="s-3"></a>

### S-3: Read-only accounts saw more than statistics (low, mended)

**What.** `GET /stats` passed on all of `gonn stats` (`internal/adminapi/calls.go`). That has `legacy_peers` with the addresses that they connect from and are fed at, and the errors of failed stores and of the disk, with paths. A legacy peer has no login, and gonn knows it by its address alone. `GET /overview`, `GET /attention` and `GET /metrics/peers` leave all of this out on purpose.

**Evidence.** The answer to a read-only session had `"legacy_peers":[{"name":"secretpeer","from":["192.0.2.17"],"outbound":"192.0.2.99:119"}]`.

**Mend.** A read-only account gets the numbers that its pages use, named one by one. When admission has stopped, the page shows it the state and not the reason. Full accounts get all, as before. `TestTheStatisticsOfAReadOnlyAccount`. **This departs from the words of T-03**, which opens the whole JSON to read-only accounts, in favor of US-01.

<a id="s-4"></a>

### S-4: Read-only accounts could take all places (low, mended)

**What.** All admin accounts share 16 requests at once (`enter` in `internal/adminapi/frame.go`). One read-only account could keep them busy, and everybody else got `busy`. The commands were not affected.

**Mend.** A read-only account gets a place only while fewer than 8 are taken. `TestReadOnlyAccountsLeavePlaces`.

## Notes

- **N-1: A successful login leaves no trace.** Failed ones are in the log with their address. After a stolen password, nothing says from where and when somebody was in. The reference says "gonn does not log successful logins", so this is a decision. It should change for `service=admin` before stage 2, when a session can change the site.
- **N-2: A peer's own change of its subscription is neither in the journal nor in the log.** The report of T-01 says so and why.
- **N-3: Another host of the same domain can disturb the login.** It can set a second cookie of the same name, and gonn then takes neither: the admin cannot log in with that browser until it is deleted. If the attacker has an admin account, the victim can also land in the attacker's session, whose name is at the top of each page. The prefix `__Host-` would prevent both, but it needs the path `/`, and then the cookie goes to all apps.
- **N-4: The last account with full access can be removed or disabled,** by command only. That is no trap, since the web cannot do it (ADR 0003) and a command makes a new one.
- **N-5: The history of a peer stays for 90 days under its name.** If the operator gives the name of a removed peer to somebody else, the new one sees the past of the old one in the peers' app. The queue is deleted in that case, the history is not.
- **N-6: Whoever can reach the login page learns** that gonn runs here, its build, and whether there is an admin account at all. US-01 wants the last one.

## What was checked and is sound

**1. The door (US-02)**

- Without a session, each call answers `401 no_session`, and unknown paths `404`. `TestEachCallIsGuarded` goes through all registered calls, also with the cookie of a reader. The logins of a reader and a peer got `401` at a running daemon.
- An unknown name and a wrong password get the same status, headers and text, and both cost one hash. A name's wait grows whether or not the name exists. The address behind a proxy counts only from `web.trusted-proxies`, from the right (`TestClientAddress`). An IPv6 address counts as its /64.
- Sessions end after 1 and 12 hours, and at once after `rotate`, `disable`, `remove`. `access` applies at the next request. They do not come back after `enable`. A request is checked again after its body. An action that has begun goes on, as decided.
- The cookie is `Secure`, `HttpOnly`, `SameSite=Strict`, with the path `/admin/` and no domain. Each login has a new secret, of 32 random bytes, of which gonn keeps only the hash. The readers' app has another name and path.
- Another site, another port and `Origin: null` get `403`, on a GET and on the login too. Without `Sec-Fetch-Site`, `Origin` decides. A form cannot send a request at all, since each needs the header `Gonn-Build` and JSON.
- Every page has `default-src 'self'` and `frame-ancestors 'none'`. Attachments are downloads or one of four kinds of images, checked by their bytes, with `sandbox`; sources are plain text. Errors are plain text or JSON. All have `nosniff`, so none can be loaded as a script or stylesheet either.

**2. Read-only accounts.** The nine calls open to them read only; `New` panics for one that changes something. The journal is `403`. The files of the app are the same for everybody and have nothing of the site.

**3. Actions.** The only arguments from the web are those of the journal's filter. Values stand in fixed places, so none can become the name of an option. Empty, negative, huge, long, binary and doubled values gave a refusal or an empty list. Account changes run under the daemon's mutex, and a login is checked against the accounts again after its hash.

**4. The journal.** The author comes from the caller and not from the request, and no account can be called `command`. Failed changes are entered too. Passwords are left out by the table of actions, and `TestNoActionEntersAPassword` goes through all. The logs of my daemon had none. Names with line breaks are quoted.

**5. Resources.** A client without a header is cut off after 5 seconds, one with a slow body after about 30. A login has at most 16 KiB. Without an account, only four hashes run at once. The largest question to a new history took 11 ms; T-08 has the times for a full one. An account has at most 20 sessions.

**6. The app.** It has no `innerHTML` or the like. All links are made from its own patterns, with encoded names, or are chapters from gonn's own list. It stores nothing in the browser. After a logout, the page and its address are cleared. A page from the back-forward cache asks for its session when it is shown; what it had can be seen for that moment.

**7. Peers.** The login of one peer gets the same `403`, byte for byte, for another peer and for one that does not exist. Each series is named in the code, and its owner is compared before it is sent (`TestAPeerSeesNothingOfAnother`, `TestValuesOfAnotherPeerAreLeftOut`).

**8. Files.** `admins.yaml`, `metadata.sqlite` and the history are `0600` in directories of `0700`. A reload refused an account file with `0644` and a broken one, kept the accounts in use, and did not quote the file. A damaged history was set aside, and gonn started.

**9. Supply chain.** `go.mod`, `vendor` and the packages for the web are as before the epic. A fresh build of all three apps from the sources is `web/dist`, byte for byte.

## Not checked

- No real browser took part. What is said of browsers follows from the headers and the standards.
- Nothing ran behind a real proxy.

## For stages 2 to 4

- **Text with a structure of its own must be checked in the call:** `group.apply` takes lines, and a `FlaggedThing` a name, a blank and a word. A name from a form with a line break or a blank would become a second change. Calls should refuse them, or send lists that gonn joins.
- **Never pass a list from the browser on as the end of the arguments.** What follows the fixed ones is read as options, such as `tls-ca` of `peer.outbound.set`, which ADR 0003 keeps for the commands. Name each option in the call.
- **ADR 0003 exists only as text so far.** The mark in the settings table comes with stage 4. No earlier stage may register `config.set`, or `peer.outbound.set` with a new address and the stored password.
- **The journal can be flooded.** 10,000 failed changes push out what somebody did before. The log keeps it. A limit on changes for each account would help.
- **A long action keeps its place among the 16** until it is done. A few of them make the web busy, so they need a limit of their own.
- **A panic in an action ends gonn,** as with a command, but then from a browser.
- **A new answer on this port needs `nosniff` and a type that is no script.** The preview of an article in the spam filter shows strangers' text, and must stay text.
- A new call for read-only accounts names what it sends, field by field, as `readOnlyStats` does.
