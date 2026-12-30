# Signed control messages

Real group control messages with PGP signatures, and the public keys that check them. Fetched on 2026-12-29.

## Messages

| Name | Command | Archive file | Message-ID | Signed on | Key |
|---|---|---|---|---|---|
| `big8-newgroup` | `newgroup comp.lang.go` | `comp/comp.lang.go.gz` | `<cmsg-20231010200002$0960@isc.org>` | 2023-10-10 | `big8.asc` |
| `big8-newgroup-old-key` | `newgroup comp.lang.go` | `comp/comp.lang.go.gz` | `<cmsg-20231010200002$135f@isc.org>` | 2023-10-10 | An old key of the Big 8, ID `C25D3AD3B88DA9C1`, which is not here |
| `de-newgroup` | `newgroup de.comp.hardware.massenspeicher` | `de/de.comp.hardware.massenspeicher.gz` | `<newgroup-de.comp.hardware.massenspeicher-20260618@dana.de>` | 2026-06-18 | `de.asc` |
| `de-rmgroup` | `rmgroup de.admin.net-abuse.announce` | `de/de.admin.net-abuse.announce.gz` | `<rmgroup-de.admin.net-abuse.announce-20260627@dana.de>` | 2026-06-27 | `de.asc` |
| `de-checkgroups` | `checkgroups` for all of `de.*` | `other.ctl/checkgroups.2026.gz` | `<checkgroups-2026-12@dana.de>` | 2026-12-04 | `de.asc` |
| `us-checkgroups` | `checkgroups` for `us.*` | `other.ctl/checkgroups.2020.gz` | `<cmsg-20201001225152$2aca@kodiak.killfile.org>` | 2020-10-01 | `us.asc` |

They come from the archive of the ISC, <https://ftp.isc.org/pub/usenet/control/>. Each has three files, but `us-checkgroups` only the first:

- `.article`: the article, with LF line ends and without dot-stuffing. What the archive added is gone: the line `From ` before the message, the header `Xref`, and the empty line after a message that did not end with one.
- `.signed`: the text that was signed, rebuilt from the article as INN's `pgpverify` does.
- `.sig`: the signature in `X-PGP-Sig`, as an armored file.

The two of `de.*` with a vote end with an empty line that belongs to the message: without it their signatures are bad.

## Keys

| File | Key | Fingerprint | From |
|---|---|---|---|
| `big8.asc` | RSA 4096 of 2021, `news.announce.newgroups` | `8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7` | <https://ftp.isc.org/pub/pgpcontrol/PGPKEYS> |
| `de.asc` | RSA 1024 of 1996, `de.admin.news.announce`, `<moderator@dana.de>`, in the format of PGP 2 | `5BB05288BF55194F667DC2AE16262825` | <https://www.dana.de/pgp/dana.txt> |
| `us.asc` | DSA 1024 of 1998, `us-control@lists.killfile.org` | `BB96EB2CCFD075C8E9DEC2C21DA29D87B73CAF1B` | <https://ftp.isc.org/pub/pgpcontrol/PGPKEYS> |

## Made for the tests

`made/` has signatures by keys that were made on 2026-12-29 with GnuPG 1.4.23 and thrown away. The articles have LF line ends too. Each key ended three seconds after it was made, but the one of `revoked.gpg`, which has no end.

| Article | Signed by | Keyrings |
|---|---|---|
| `primary.article` | A primary key | `expired.gpg`: the key alone. `expired-revoked.gpg`: with its revocation |
| `subkey.article` | A subkey | `subkey-expired.gpg`: the key and the subkey. `subkey-expired-revoked.gpg`: with a revocation of the subkey |
| `lasting.article` | Another primary key | `revoked.gpg`: with its revocation |
