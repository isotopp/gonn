# Control messages without GnuPG: user stories

Status: approved by the operator on 2026-12-30.

## Problem statement

gonn needs GnuPG 1.4 to check signed control messages. That program is no longer maintained. Our image builds it from source with a patch of our own, and on other systems the operator must find and install it. Where it is missing, no control message takes effect by itself. It is also the only program that gonn runs on data from strangers, with a queue, time limits and retries around it.

gonn should check these signatures itself, for the Big 8 and for `de.*`, with the same results. [ADR 0001](adr/0001-gonn-checks-signatures-itself.md) says why without a library.

## Decided with the operator (2026-12-30)

- GnuPG goes, and no OpenPGP library comes in its place.
- **The policy of the check stays as it is.** A signature by a revoked key is invalid. One by an expired key is valid, with a warning in the log.
- **The switch for the check stays,** on by default. Today it is `controls.gpg` with the value `off`. The browser may change it.
- **RIPEMD-160 is left out.** Such a message is treated like an unsigned one: it waits for review. The archive has one, of 2000 ([findings](findings.md)).
- **RSA keys below 1024 bits are refused.** The operator knew of no hierarchy with one; [there are three](findings.md#the-iscs-collection-of-keys), of which `hun.*` may still be active.
- The archive and the keys of the ISC may be downloaded for this work.
- **Each release comes with keys that were freshly downloaded,** and a command and a button in the browser refresh the keys of a site. Until now, fetching keys from the network was ruled out.
- **Six keys come with gonn:** the Big 8 and `de.*`, on; `at`, `fr`, `nl` and `us`, off. The rest of the ISC's collection has many dead and private hierarchies and three broken keys. The operator approved seven, with `fido7`. It was left out during the work, since its key is one of the broken ones: [GnuPG 1.4 refuses it too](comparison.md#fido7-never-worked).
- The release of this epic also has what is on `main` or finished and not yet released by then: at present the log line for logins of admins that succeed (`work/log-admin-logins`).

## Out of scope

- Signing the posts of readers, and checking signatures on other articles.
- Stricter rules for `de.*`, or another policy for weak keys.
- What a genuine message may do, the patterns of keys, the review list, and the present commands for keys.
- Fetching keys by itself, on a timer or for an unknown key in a message. gonn goes to the network for keys only when an operator asks.
- Key servers.
- Other formats: keys of version 5 and 6, elliptic curves. GnuPG 1.4 cannot check them either.

## US-01: The same messages are genuine as before

As an operator, I want gonn to check signatures itself, so that the messages of the Big 8 and of `de.*` take effect without another program.

- RSA keys of versions 3 and 4 and DSA keys check signatures of versions 3 and 4, with MD5, SHA-1 and SHA-2.
- **Revoked:** the signature is bad if the key or the subkey that made it is revoked, also if it is expired too. A revocation counts only if the key itself signed it: a forged one, or one by another key, changes nothing.
- **Expired:** the signature is good, and the log has the warning it has today.
- A signature that is itself past its date is bad, as today.
- A subkey counts only if the primary key has signed it for signing, and it has signed the primary key in return.
- A signature with a critical part that gonn does not know is not good.
- `gonn group control key list` shows the same keys as revoked or expired as before.
- Anything malformed, in a signature or in a key of the keyring, gives an answer and never a crash or a long wait.

Evidence: the real messages in `testdata`, each also altered in header, body, signature and key; the keyrings in `testdata/made`; a test for each rule above; a fuzz run over signatures and keys, by hand and not in `make check`.

## US-02: The new check is compared with GnuPG before GnuPG goes

As an operator, I want proof that nothing changes, since a mistake here lets strangers change my groups.

- Both checks run over the signed control messages in the [archive of the ISC](https://ftp.isc.org/pub/usenet/control/), with the public keys the ISC collects, and over altered copies.
- They also run over made cases for what the archive lacks: expired, revoked and forged parts, subkeys, DSA, each hash.
- A report in this directory has the counts and each difference with its reason. **gonn never accepts what GnuPG refuses.** Where gonn refuses what GnuPG accepts, the operator decides before GnuPG is removed.
- The cases that matter stay as tests with the expected answer, so that later tests need no GnuPG.
- A security review of the new code is done, and its findings are resolved.

Evidence: the report and `security-review.md`.

## US-03: Nothing to install

As an operator, I want signed control messages to work on every system with only the `gonn` binary.

- gonn starts no program to check a signature. The image has no GnuPG and no licence text for it, and its build has no C compiler.
- `gonn stats`, the metrics and the admin interface say whether messages are checked, and why not. The version of GnuPG is gone from them.
- The switch gets a name that fits, `controls.check-signatures`, `true` by default, in place of `controls.gpg`. The browser can change it.
- **Who had the check off keeps it off.** gonn migrates `site.yaml`: `gpg: off` becomes `check-signatures: false`, and any other value is dropped. While `GONN_CONTROLS_GPG` is set, gonn refuses to start and names the new variable, as it does for other settings that are gone.

Evidence: tests of the migration for `off`, a path and no value; `make image-test` with a real message of `de.*`; a site that has the check off before and after the upgrade.

## US-04: No waiting for a check

As an operator, I want less to go wrong when a control message arrives.

- The check takes place at once. The queue, the time limit, the second try and the question each minute whether GnuPG works are gone, with their log lines, the metric `gonn_control_messages_queue_full_total` and its row in chapter 11.
- A peer no longer gets `436` or `400` because a check was busy, slow or could not start.
- A flood of signed messages does not slow the feed.
- Keys of more than 16384 bits, which would make a check slow, and RSA keys below 1024 bits are refused at import. A site that has one already keeps it in the list, and its messages wait as `cannot be checked`.

Evidence: the time of a check for the largest key; `make relay-load` against v0.9.1; a flood of signed messages beside a feed.

## US-06: Each release has fresh keys

As an operator, I want a new gonn to bring the keys as the hierarchies publish them now.

- `make control-keys` downloads the keys that come with gonn from where they are published, and writes them to `internal/controlkeys/keys`. It is a step of making a release, in chapter 16. The changes are looked at and committed like code.
- **A key with another fingerprint, or one that is gone, stops it** with a message. Whoever makes the release then checks the new key with the hierarchy, and enters its fingerprint by hand.
- The build and the release on GitHub download no keys. So a binary has exactly the keys in its commit.
- `at`, `fr`, `nl` and `us` come along too, **switched off**, each with its own groups. An operator switches on what they want. The Big 8 and `de.*` stay on for a new site.
- An upgrade alone changes no key of a site. `gonn group control key defaults` adds the missing ones, as today.

Evidence: a test server with the same keys, a newer copy, another fingerprint and a missing key; the fingerprints compared with INN's `control.ctl`.

## US-07: Refresh the keys of a site

As an operator, I want to fetch the present copies of my keys with one command or one click.

- `gonn group control key refresh`, and a button on the page "Control keys", fetch the published copies and say for each key: unchanged, updated, or not found there.
- **The same key** (fingerprint, algorithm and size) is updated at once: new user IDs, a new end date, a revocation. Its groups and whether it is on stay. What the site knows is never lost: a revocation stays, also if the published copy lacks it.
- **A new key for a hierarchy is never taken without a yes.** gonn shows it with its fingerprint beside the old one. The operator compares it and confirms, as at an import. The new key gets the groups of the old one, which stays until the operator switches it off.
- gonn fetches only over HTTPS with a checked certificate, only from addresses that are built in, with limits for size and time. Neither the browser nor a message can name an address.
- If a source cannot be reached or sends nonsense, nothing changes, and the operator reads why. Feeds and readers do not wait meanwhile.
- The journal and the admin log have each change.

Evidence: a test server for each case: unchanged, a revocation, a revocation that is missing, a new key, too large, too slow, a wrong certificate; the same through the browser.

## US-05: The documentation says it

- The handbook (chapters 3, 5, 7, 11, 15, 16, 17 and 18), the references and the example alerts no longer ask for GnuPG.
- Chapter 15 says that gonn checks the signatures, and still says how weak those of `de.*` are.
- Chapter 16 says what to do at the upgrade: remove `GONN_CONTROLS_GPG`; GnuPG 1.4 can be uninstalled; what going back to the older version needs.
- Chapter 7 describes the refresh, and that gonn goes to the network for it. Chapter 15 says what a refresh trusts: the server and its certificate, since the files are not signed.
- `developer/future-work.md` no longer names GnuPG as part of gonn.

Evidence: no mention of GnuPG is left in `docs/`, except for the upgrade and for commands with which an operator looks at a key.

## Definition of done

The criteria hold with the evidence named. `make check`, `make web-test`, `make vulncheck` and `make image-test` pass on the merged result. The code review's findings are resolved. `demo.md` shows a genuine, an altered and an unsigned message, one by a revoked and one by an expired key, on a system without GnuPG. `CHANGELOG.md` has the entry, under one heading with the logins of admins.

## Notes

- **A refresh finds little today.** The two sources last changed in 2023 and 2016. Its worth is a revocation or a new key later on. INN says that `control-archive`, from which its list of hierarchies came, is no longer maintained. So the source may have to change, and the addresses are in one place.
- **Two stages in one release.** US-01 and US-02 come first, with GnuPG still doing the work. US-03 and US-04 start after the comparison. If it fails, `main` has lost nothing. US-06 and US-07 do not depend on it.
- GnuPG 1.4 for the comparison comes from the build stage in our `Containerfile`, run in Podman.
- `internal/pgpcontrol` keeps the rebuilding of the signed text and the reading of packets. New is what `program.go` and `judge` did.
- **`site.yaml` goes to version 3,** which an older gonn refuses. The migration keeps a copy of the old file, as before.
- DSA stays: `us.*` still signs with it. Go marks its package as deprecated for new uses, but keeps it for checking old signatures.
- `gnupg_version` leaves the output of `gonn stats --output json`. The interfaces for peers and readers do not have it, so their versions stay.
