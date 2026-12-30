# T-04: Security review of the signature check

Done on 2026-12-30 by a reviewer who did not write the code, from `4b174ac8`.

**Result: no way was found to have a message accepted that the owner of a key did not sign.** Two kinds of revoked key counted although GnuPG 1.4 refuses them, and one article could keep a session busy for many seconds. These and the smaller findings are fixed, each with a test. What is left for T-09 is at the end.

Looked at: `verify.go`, `signature.go`, `key.go`, `signedtext.go`, the parts of `check.go` that stay, and their callers in `internal/controlkeys` and `internal/admission`. Not looked at: `program.go` and `Program.Check`, which go in T-05.

## Findings

| # | Severity | What could happen | Now |
|---|---|---|---|
| 1 | High | **A slow header.** Each continuation line was added to the value of its header by itself, so the time grew with the square of their number. An article with 1 MiB of lines such as ` x` took 4.3 s to read, and one of 2 MiB took 13 s. gonn reads the headers before the signature, so it needed no key, and any stranger could send it. GnuPG had no part in it: v0.9.1 has the same code. | The lines are joined once: 14 ms for the whole check |
| 2 | High | **A revocation with RIPEMD-160 was passed over.** The key went on counting. GnuPG 1.4 says that it is revoked. | The key is not used: `the key may be revoked: gonn does not know the hash 3`. The same for a subkey |
| 3 | High | **A revocation by another key was passed over,** although the owner had named that key for it (a designated revoker). GnuPG 1.4 sees it if it has the other key. | A key with such a revocation is not used, and the reason names the other key. gonn does not check that revocation, since a site rarely has the other key |
| 4 | Medium | **A small key file took long to read.** 256 KiB have room for 14 RSA keys of 16384 bits, each with 500 signatures of a few bytes: 35 s. A DSA key of 16384 bits took 13 ms for each signature. It needs an operator who imports the file, or later a bad download server. | An RSA signature more than 8 bytes shorter than its key is refused before the arithmetic. DSA keys count from 1024 to 3072 bits |
| 5 | Medium | **DSA keys below 1024 bits counted.** They can be broken, as RSA keys of that size can. | Refused. All DSA keys in the ISC's collection have 1024 |
| 6 | Low | **A revocation behind a photo was dropped,** from the saved keyring too. GnuPG 1.4 passes over it as well, but signatures get there when two copies of a key are joined. | It counts |
| 7 | Low | **A revocation that does not name its key was passed over.** GnuPG 1.4 does so too. | It is checked with the key it is on |
| 8 | Low | **A LF alone in the body gave the same signed text as CRLF.** A `checkgroups` changed that way keeps its signature but has fewer lines, and could remove groups. NNTP refuses such an article, so it never got here. | The check refuses a CR or LF alone |
| 9 | Low | **The end date of a key could change from one start to the next,** if two names were signed in the same second. Only the warning depends on it. | The earlier end counts, as with GnuPG |

Findings 2, 3, 6, 7 and 9 were tried with the GnuPG 1.4.23 of the image v0.9.1. After the fixes, the comparison over the 12,030 real messages of the archive gave the same counts as in [`comparison.md`](comparison.md). In the made cases, gonn accepted nothing that GnuPG refused.

Severity is that of the new check, if it had been released so.

## Tried, and held

**Another meaning for a genuine signature**

- Version 3 as version 4 and the other way, class 00 as 01, another hash, another time, and a signed part cut off. The end of what version 4 hashes would be class `ff` in version 3, which is refused.
- A signature of the key on itself, a name or a subkey, sent as one of an article. Its class is hashed, and only 00 and 01 are taken.
- What stands in the unsigned part. gonn takes from there only the key ID, to find the key, and the signature by a subkey, which it checks.

**Another article with the same signed text**

- The list of signed headers is itself signed, so headers cannot be moved, left out or swapped. A signed header that is there twice, is malformed, or has a line of only blanks is refused.
- What stays open: blanks at the end of a line, and a signed header that is empty or missing. Neither changes what a control message does.
- An old message with a new `Injection-Date`, which is not signed. gonn goes by the time in the signature.

**Keys**

- Two keys with one ID: each is tried, and the one that fits decides. A key ID proves nothing by itself.
- The subkey of somebody else in a key, or a subkey put into a copy of a key: both must have signed that they belong together.
- Another key with the fingerprint of one in the format of PGP 2. It is a byte shorter. For a key of 1024 bits, such as that of `de.*`, it is too short to count. For a longer one, the size must be compared, which the import does.
- The same key twice in a keyring, once without its revocation: `controlkeys` refuses to load it.
- RSA: Go checks the whole padding and refuses numbers that are not below the modulus. Even or tiny exponents and even moduli are refused. DSA: 0 and numbers out of range are refused, and so are 1 for `g` and `y`, and a hash shorter than `q`.
- Nobody can make a key unusable with a message: a check changes nothing in the keys.

**Crashes:** none. Each fuzz target ran for 3 minutes on the fixed code:

| Target | Inputs |
|---|---|
| `FuzzCheck` | 3.2 million |
| `FuzzKeyring` | 30.8 million |
| `FuzzParseKeyring` | 19.6 million |
| `FuzzSignedMessage` | 22.5 million |

## The worst times

On an Apple M5 Max, one processor, after the fixes. A small server may take several times as long.

| From a stranger: one article | Time | Memory taken in all |
|---|---|---|
| 1 MiB of continuation lines | 14 ms | 25 MB |
| 1 MiB of short headers | 11 ms | 2 MB |
| 1 MiB of short lines in the body | 17 ms | 2 MB |
| 16 MiB of continuation lines | 207 ms | 384 MB |
| 16 MiB of short lines in the body | 272 ms | 39 MB |
| Signature by an RSA key of 16384 bits with the largest exponent | 4.5 ms | |
| Signature by an RSA key of 4096 bits | 0.1 ms | |

The time for the text counts only up to the largest article that the site takes. A long key costs time only if the operator imported it.

| From an operator or a server: keys | Time |
|---|---|
| 256 KiB, one RSA key of 16384 bits with as many signatures as fit | 0.6 s |
| 256 KiB, 14 DSA keys of 3072 bits with 500 signatures each | 3.8 s |
| A keyring of 4 MiB, one key with 29,000 subkeys | 1.1 s |

## For T-09, the refresh

- **Join the packets, read the result, and keep the old key if the new one is `Unusable`.** A server can add a damaged signature or a false revocation by a named key, and the key would no longer count. That is safe, but the server must not decide it alone.
- **Compare the size too, not only the fingerprint,** before a key in the format of PGP 2 is taken as the same.
- **Put the signatures of a subkey behind that subkey.** A revocation of a subkey that stands behind another one is not found. Those of the key itself count anywhere.
- **Bound the text before `ParseKeyBlocks`.** Reading takes up to 4 s for each 256 KiB, so it must not hold the mutex of the daemon.
