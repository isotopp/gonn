# Security: user stories

Status: approved in advance by the operator on 2026-12-30. Planning input: [findings](findings.md).

## Problem statement

gonn is in use on the open Internet. A stranger can stop it by opening connections, or keep it busy for a minute with a few megabytes of articles. One reader can take all sessions or guess the passwords of others. The operator needs gonn to go on serving peers and readers while somebody tries this.

## Out of scope

- Floods that fill the line.
- A limit on the groups that an article of a peer may name. Once S-02 is fixed, they cost nothing worth a limit.
- A share of the ingest places for each peer. After the fixes no article holds a place for long.
- Privacy, and the second factor.

## US-01: Connections do not stop gonn

As an operator, I want gonn to go on when somebody opens connections without end, so that a stranger cannot switch it off.

- With no file left, a `gonn` command fails and the daemon goes on. It works again when files are free.
- The web port has a limit in all and one for each address, below what NNTP and the stores need. With the web port full, a peer and a reader still log in over NNTP.
- A site behind a proxy is not shut out by the limit for an address.
- The log says that connections were refused, at most once a minute.

Evidence: a daemon test with few files allowed, which fails today.

## US-02: No article takes long

As an operator, I want each article to be handled in a time that grows with its size and no faster, so that no stranger can hold up my peers.

- The largest article that the limits allow is filed, refused, mailed to a moderator and answered in well under 0.1 s on this machine, whatever is in it.
- What is taken and what is refused stays the same, but for a `checkgroups` with more than 1,000 hierarchies, which is not read, and logged.
- Every parser that sees an article first has a fuzz test.

Evidence: one test over all five findings; the trial over NNTP with 32 articles repeated; `make load` and `make relay-load` no slower.

## US-03: The review list can be used

As an operator, I want to open the list of control messages whatever strangers have sent.

- A full list opens in under a second, in the terminal and in the browser. Long scopes are cut, with their number.
- An unsigned `checkgroups` for groups that I do not carry makes room for a message about groups that I do.
- The script shows no character that turns or hides text.

## US-04: The newsreader stays usable

As a reader, I want to open and answer every article without my browser stopping.

- No text of 1 MiB takes our code longer than 0.1 s to show, to answer or to make a rule from. The time of the browser for its layout does not count.

## US-05: My account is no key to those of others

As a reader or peer, I want nobody to guess my password at full speed, even if they have an account.

- Somebody who logs in as themselves in between is locked out after the same number of names as somebody who does not.
- One device with an old password does not lock out others behind the same address.
- Nobody can keep me out by guessing at my name from elsewhere.

## US-06: One account or network cannot take all places

As a peer or reader, I want to log in while somebody else uses up what they can get.

- One reader account has at most as many sessions as the setting says, 16 by default. A quarter of the sessions is never given to readers.
- With the places before login full from one IPv6 /48 or from 16 IPv4 addresses, a peer from elsewhere gets in.
- With 600 web logins of one account waiting, another reader waits for a hash or two.
- `HDR`, `OVER` and `NEWNEWS` over large ranges wait for their turn as `XPAT` does. Ordinary newsreaders notice nothing.

## US-07: The log stays readable

As an operator, I want the log to have what I need when I look for an attack.

- No value from an article makes a line longer than about 300 bytes.
- An address that is locked out gives one line a minute, with the number of attempts, over NNTP and the web. The first failures have a line each, so fail2ban works as before.

## US-08: Transfers cannot be misused

As a peer, I want nobody to speak in my session or to block an article before it comes.

- An article with a dot after a bare LF gets `439`, and nothing behind it runs as a command.
- An oversized article blocks a Message-ID only if its header has that ID.
- A feed between two gonn sites gets through while somebody guesses at the peer's name.

## US-09: A leaked secret can be made useless

As an operator, I want a changed password to work at once, and secrets not to be written where I do not expect them.

- A new password of a peer ends the sessions of the old one.
- `gonn` sends no password to a socket that belongs neither to the caller nor to the owner of the site.
- The value of an unknown setting is not in the journal. The table of secrets names the passwords of removed peers. gonn warns at start if others can write to the site directory.

## US-10: The examples are safe to copy

As an operator, I want to follow the handbook without opening a hole.

- The certificate hook writes nothing as root below a directory of gonn's.
- The container examples have the version of the release, `NoNewPrivileges` and `DropCapability=all`.
- The example for a proxy sends `Strict-Transport-Security`. The handbook says what peers can really do.

## US-11: Releases are made from what I committed

As an operator, I want nothing that a test downloads to get into a release.

- The publish job takes only the images it wants, outside its checkout. Actions are named by commit.
- `make control-keys` never loses a revocation.

## Notes

- **Decided by Claude, confirmed by the operator on 2026-12-30:** sessions of a peer end when its password changes (US-09, the handbook says otherwise today); the numbers 16 and a quarter (US-06); a scope of more than 1,000 hierarchies is not read (US-02).
- New settings are additions to `site.yaml`; nothing has to be changed after an update. `v1` of the JSON interfaces stays as it is.
