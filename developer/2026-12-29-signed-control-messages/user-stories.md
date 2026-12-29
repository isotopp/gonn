# Signed control messages: user stories

Status: approved by the operator on 2026-12-29.

## Problem statement

Group control messages (`newgroup`, `rmgroup`, `checkgroups`) wait for the operator, who must find out by hand whether each is genuine. The administrations of the Big 8, `de.*` and other hierarchies sign theirs with PGP. gonn should check these signatures and act on a message that is genuine as if the operator had approved it.

Two facts shape the work:

- **GnuPG 2.1 and later cannot check `de.*`.** That hierarchy signs with an RSA-1024 key of 1996 in the PGP 2 format, and with MD5. GnuPG 1.4 is needed; 1.4.23 is its last release.
- **gonn refuses most real `newgroup` messages today.** They are posted only to the group they create, for example `Newsgroups: comp.lang.go`, and gonn rejects an article that names no carried group (`internal/admission/admission.go`). Such a message never reaches the review list.

## Decided with the operator (2026-12-29)

- gonn runs `gpg` 1.x, latest release, as a program. The container image has it.
- A message with a good signature needs no further manual step, for all three commands.
- Each key has a pattern of groups that it is good for, usually a list of hierarchies.
- `gonn init` brings the keys of the Big 8 and `de.*`, switched on. The operator imports others.
- Group control messages are filed in control groups, as INN does.
- Cancels move to `control.cancel` too. This settles the item "Control messages in the groups they name" in `developer/future-work.md`.

## Out of scope

- Signing the posts of readers, and checking signatures on ordinary articles or in `Approved`.
- Moderator addresses from control messages: dropped, see `developer/future-work.md`.
- Fetching keys from the network. The operator brings the file.

## US-01: Genuine messages are recognised

As an operator, I want gonn to check the signature of each group control message, so that I can tell genuine ones from forged ones.

- gonn rebuilds the signed text from `X-PGP-Sig` as INN's `pgpverify` does, and has `gpg` check it.
- A signature counts only if the key is active and its pattern matches every group the message names: the group of a `newgroup` or `rmgroup`, all of the scope of a `checkgroups`. The `Control` header must be among the signed ones, and no signed header may occur twice.
- The review list says `unsigned`, `unknown key` or `cannot be checked` for each message that waits. A message with a bad signature is logged and not listed.
- Without a usable `gpg`, gonn runs as today, and says at start and in `gonn stats` that it checks nothing.

Evidence: tests with real messages of the Big 8 and `de.*`, and with each of them altered in a header, the body, the key and the scope.

## US-02: Genuine messages take effect

As an operator, I want a genuine message carried out at once, so that my catalogue follows the hierarchies without work.

- A good `newgroup` creates or changes the group, a good `rmgroup` removes it, and a good `checkgroups` brings its scope in line, removals included, with the same result as an approval by hand.
- The journal has one line for each change, with the command, the groups, the Message-ID and the key.
- A replay changes nothing: an older message than the last one applied for the same group or scope is not applied.
- A genuine message signed longer ago than `articles.history-window` waits for review: the Big 8 do not sign the date by which gonn judges an article's age, so anyone could send an old one again (the operator, 2026-12-29).
- Unsigned messages wait for review, as today.

Evidence: tests that compare the catalogue with the one after an approval by hand; a test for the replay.

## US-03: Messages for groups the site does not carry arrive

As an operator, I want a genuine `newgroup` accepted although nobody carries its group yet.

- A group control message with a good signature is accepted when it names no carried group. It is applied, filed and relayed.
- Control messages are filed in `control.newgroup`, `control.rmgroup`, `control.checkgroups` and `control.cancel`, and no longer in the groups they name. gonn has these groups without an entry by the operator. Readers see them only if their account allows it.
- What peers get does not change: subscriptions go by the `Newsgroups` header, as today.
- Without a good signature it is refused, as today.
- Many such messages at once cannot slow the feed: few `gpg` processes run at a time, each with a time limit.

Evidence: a feed test with a real `newgroup`; `make load` and `make relay-load` against the baseline.

## US-04: The operator manages the keys

As an operator, I want to see, import, limit and remove keys.

- Commands list the keys with fingerprint, user ID, pattern and state; import one from a file, showing the fingerprint first; set its pattern; switch it on or off; and remove it.
- The age of a key and its expiry date do not matter: a key that is in the set and on is used, with a warning in the log if it is past its expiry date (the operator, 2026-12-29).
- The keyring is in the site directory, private to gonn, and part of the backup of the configuration.
- `gonn init` installs the keys of the Big 8 and `de.*` with their patterns, switched on. One command installs them on a site that exists already.
- The handbook says what follows: a genuine `checkgroups` for `de.*` adds the whole hierarchy. An operator who carries only a part narrows the pattern of the key or switches it off.

Evidence: command tests; the fingerprints of the installed keys compared with those that the hierarchies publish.

## US-05: gpg 1.4 is there

As an operator, I want the container to work without more steps, and to know what to install on a host.

- The image has GnuPG 1.4.23 for amd64 and arm64, built from the signed source, and `make image-test` checks a real `de.*` message with it.
- A setting names the program. The handbook says how to get GnuPG 1.4 on Debian and on Enterprise Linux.

## US-06: The documentation says it

Chapters 5, 7, 12, 15, 17 and 18, the CLI, settings and site directory references, and "What gonn does not have" describe the checks. Chapter 15 says what a signature is worth: the key of `de.*` is short and its hash is broken, so it stops ordinary forgers and not an attacker with means.

## Definition of done

The criteria hold with the evidence named; `make check` passes on the merged result; `demo.md` shows a genuine, an altered and an unsigned message; `CHANGELOG.md` has the entry.

## Notes

- To be tried first, in the first ticket: that GnuPG 1.4.23 checks both the `de.*` and the new Big 8 messages. The research checked `de.*` with a program of its own, and the Big 8 with `gpgv` 2.5.
- Alpine, the base of the image, has no package of GnuPG 1.4 in the releases looked at (3.23, 3.25, edge). GnuPG 1.4 gets hardly any maintenance. It reads input from strangers here, so it runs with a time limit, without network, and with a keyring that has only public keys.
- `de.alt.*`: anyone may create groups there, so its `newgroup` messages are often unsigned. They keep waiting for review.
