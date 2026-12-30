# Findings: which keys and signatures are in use

Looked at on 2026-12-30: every `checkgroups` in the [archive of the ISC](https://ftp.isc.org/pub/usenet/control/) (1993 to 2026, 2758 different signatures), and all files for `fj`, `fr`, `it`, `nl`, `pl`, `uk` and `us` (7798, of which 1404 could not be read by the script used). The other hierarchies' `newgroup` and `rmgroup` messages were not looked at.

## Hashes and algorithms

- MD5 with RSA in the old format is the most common by far, and still in use (`de`, `fido7`).
- **RIPEMD-160: one message,** of `us` in the year 2000, by a key that is not in the ISC's collection. In the `checkgroups`, none.
- **DSA is in use:** `us` signs with a DSA key, up to 2026.
- One `checkgroups` has an EdDSA signature. GnuPG 1.4 cannot check those either.

## The ISC's collection of keys

[`PGPKEYS`](https://ftp.isc.org/pub/pgpcontrol/PGPKEYS) has 100 keys, those of the Big 8 and `de.*` included. It was last changed on 2023-08-06. [dana.de](https://www.dana.de/pgp/dana.txt), the source for `de.*`, was last changed on 2016-11-26. Neither file is signed. gonn's keys are the same as in these files today.

**Three keys have fewer than 1024 bits:**

| Hierarchy | Bits | Last seen |
|---|---|---|
| `hun.*` | 512 | `checkgroups` signed in 2022; a file of the hierarchy changed in March 2025 |
| `relcom.*` | 768 | 2003 |
| `opennews.*` | 512 | 2005 |

**Public hierarchies in the collection whose key signed a `checkgroups` in 2023 or later,** besides the Big 8 and `de.*`: `at`, `fido7`, `fr`, `nl`, `us`.
