# ADR 0001: gonn checks the signatures of control messages itself

Status: accepted, 2026-12-30.

## Context

gonn takes keys and signatures apart itself, and runs GnuPG 1.4 for the rest: the check of the signature, and which keys are revoked or expired. GnuPG 1.4 is no longer maintained. The image builds it from source with a patch, and other systems must install it. Later versions of GnuPG refuse the key and the signatures of `de.*`: RSA 1024 in the format of PGP 2, with MD5.

## Options

| Option | Big 8 | `de.*` | |
|---|---|---|---|
| [`github.com/ProtonMail/go-crypto`](https://github.com/ProtonMail/go-crypto) 1.5.2 | yes, by its source | no | Maintained. Refuses keys and signatures of version 3, and has no MD5; no setting changes that. |
| `golang.org/x/crypto/openpgp` | probably | probably | Unmaintained, and [declared unsafe](https://pkg.go.dev/vuln/GO-2026-5932). `make vulncheck` would report it. |
| The Go standard library and gonn's own parser | yes, tried | yes, tried | No new dependency. The code is ours to maintain. |

A prototype of about 40 lines for the third option accepted the four real messages in `internal/pgpcontrol/testdata` whose keys we have, and refused each one after a change to its text.

## Decision

The third option. gonn computes the hashes and checks RSA and DSA with the standard library. It only reads public keys and checks detached signatures of a text. It has no secret keys, encryption, compression or trust model.

## Consequences

- No program to build, install, patch or time out, and nothing from a stranger reaches C code.
- A mistake in this code could let a forged message change the groups. So the epic compares it with GnuPG 1.4 before GnuPG goes, and has a security review.
- MD5 and keys of 1024 bits stay accepted here, and only here. The signatures of `de.*` are as weak as before.
- It is no base for signing or checking articles in general. That can use the ProtonMail library.
