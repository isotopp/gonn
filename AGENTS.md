# Working on gonn

## Versions of the JSON interfaces

`/peers/api/v1/` and `/readers/api/v1/` keep their promises to the authors of clients.

- **Additive changes keep the version:** a new call, a new field in an answer, a request field that may be left out, an error code for a new case, a higher limit. Enter them in `internal/apirecord/*-v1.txt` and describe them in `docs/reference/`.
- **Any other change needs a new version, and the operator's approval before you build it.** So does removing an old version. Stop and ask.
- When `TestTheCodeKeepsTheRecord` says `breaks the version`, change the code back. Never change the record to make it pass.

[ADR 0001](developer/done/2026-12-17-web-versions-and-handbooks/adr/0001-versions-of-interfaces-and-apps.md) has the full table.
