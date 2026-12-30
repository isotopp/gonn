# The new check compared with GnuPG 1.4.23

Run on 2026-12-30 with the GnuPG of the image v0.9.1, on Linux for ARM. Both checks got the same articles and the same 101 keys: all keys of the ISC's collection, the short ones too.

**Result: in the last run, gonn accepted nothing that GnuPG refused.** On real messages, the only difference is the one decided before: gonn takes no RSA key below 1024 bits.

## Real messages

12,030 messages with different signatures, from the parts of the archive named in [`findings.md`](findings.md). Each was tried as it is in the archive and without the empty line that the archive adds; every fourth also with a changed body, a changed `Control`, and one bit changed in the signature.

| Tried | Both good | Both bad | Both unknown key | Both cannot be checked | Different |
|---|---|---|---|---|---|
| As in the archive | 9 | 9492 | 2182 | 189 | 158 |
| Without the added line | 5814 | 3687 | 2182 | 189 | 158 |
| Changed body | 0 | 2383 | 543 | 45 | 36 |
| Changed `Control` | 0 | 2383 | 543 | 45 | 36 |
| Changed signature | 0 | 2337 | 601 | 40 | 29 |

- All that differ are signed with a key of 512 bits. GnuPG calls 158 of them good without the added line; gonn says `cannot be checked`.
- 3687 are bad for both, without the added line. The cause was not looked into; the two checks agree on them.
- Where both say good, the key, the time and the mark for an expired key are the same.

## `fido7.*` never worked

The key of `fido7.*` in the ISC's collection has signed neither itself nor its name. GnuPG 1.4 refuses such a key as a "bad public key", so its messages `cannot be checked` in gonn today either. A first version of the new check took the key, and called 109 messages good. The signatures do fit, but the rule for this epic is that gonn accepts nothing that GnuPG refuses. So gonn asks for such a signature too, and says so at the import. Thus the key does not come with gonn, although the stories name it.

## Keys

Revocations and end dates of all 101 keys are the same. None is revoked, and one has an end.

## Made cases

The cases of `verify_test.go`, with keys made for the test, and 12,000 keyrings with one byte changed, or a packet left out or doubled. What the first runs found, and what gonn does now:

| Found | Now |
|---|---|
| A revocation that is damaged was passed over, so the key counted | A key with a signature that cannot be read is not used |
| A subkey that is there twice could count by the copy without the revocation | Both are one subkey |

gonn is stricter than GnuPG in these cases:

| Case | GnuPG | gonn |
|---|---|---|
| A subkey that is only for encryption signs | good | cannot be checked |
| A subkey is bound again after its revocation, or is there twice | good | bad, revoked |
| A revocation stands behind the names and not before | good | bad, revoked |
| More than 500 signatures by the key on itself | good | cannot be checked |
| Some kinds of damage in a signature on the key | good | cannot be checked |

For a hash that gonn does not know, it says `cannot be checked` even if the text was changed. GnuPG knows RIPEMD-160 and says bad.

## Run it again

The messages are not in the repository. `internal/pgpcontrol/compare_test.go` went with the program; commit `4b174ac8` has it. It compares real messages when `GONN_COMPARE` names a directory with `*.gz` of the archive and `PGPKEYS`, and `GONN_TEST_GPG1` names the program. The damaged keyrings came from a test that was not kept.
