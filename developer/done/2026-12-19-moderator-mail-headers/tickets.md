# Moderator mail headers: tickets

Derived from the [user stories](user-stories.md). The operator pre-approved these tickets on 2026-12-19, together with the stories, so they were not shown before the work.

```mermaid
flowchart TB
  T01["T-01: Reply-To on wrapped mail"] --> T02["T-02: Plain mail from the site"]
  T03["T-03: Documentation"]

  classDef done fill:#2da44e,stroke:#116329,color:#ffffff,stroke-width:1px
  classDef inflight fill:#f5b942,stroke:#7d4e00,color:#000000,stroke-width:4px
  classDef todo fill:#cf222e,stroke:#82071e,color:#ffffff,stroke-width:2px,stroke-dasharray:6 4
  class T01,T02,T03 done
```

🟢 done · 🔶 in flight · 🟥 not done

| Ticket | Stories | Prerequisites | Merge commit |
|---|---|---|---|
| 🟢 [T-01: Reply-To on wrapped mail](#t-01) | US-01 | none | `76a343df` |
| 🟢 [T-02: Plain mail from the site](#t-02) | US-02 | [T-01](#t-01) | `7c1eac86` |
| 🟢 [T-03: Documentation](#t-03) | US-03 | none | `4c203452` |

## Integration

- Branch `epic/moderator-mail-headers`, started from `2f5c9782` (`main` at v0.5.1 with the stories, 2026-12-19).
- The coordinator implements the tickets itself, each in its own worktree and branch from the integration branch, and merges them one at a time. The epic is three small tickets, so agents would cost more than they save.
- **Shared code:** T-01 and T-02 both change `internal/moderators/mail.go` and its test, so T-02 waits for T-01. T-03 touches only `docs/` and can run beside them.
- Each ticket ends with a report in `reports/`, committed on its branch.
- All tickets merged and verified with `make check` on 2026-12-19. The [code review](code-review.md) found two folding faults and three wording gaps, fixed in `fe33b30a`; `make check` passes after the fixes. The [demo](demo.md) ran at that revision, except the DMARC check at a real provider, which awaits the operator.

## Shared definition of done

- Code tickets are written test first (red, green, refactor), with package tests only; the epic adds no daemon test, and its tests run in well under a second.
- `go vet` and the package tests pass on the ticket branch; `make check` passes on the integration branch after the merge.
- The ticket's report is committed and merged with its work.

<a id="t-01"></a>

### T-01: Reply-To on wrapped mail

**Outcome.** `moderators.Mail` writes a `Reply-To` field into a wrapped mail (US-01).

**Interface.** A function in `internal/moderators` that gives the reply address list of a post from its headers: the parsed `Reply-To` if present and valid, else the parsed `From`, written with `net/mail`'s `Address.String` and folded at the commas so that each line stays within 78 characters. T-02 uses it too.

**Acceptance criteria and tests** (in `mail_test.go`):

- A post with `Reply-To: Bob <bob@example.org>` and another `From`: the mail's `Reply-To` is `"Bob" <bob@example.org>`.
- A post with `From` only: `Reply-To` is its addresses.
- A `Reply-To` that does not parse: `Reply-To` is the `From` addresses.
- A display name with a quote or a backslash, and one with `ü`: the field decodes to the same name, and the mail has no byte over `~`.
- A `From` with several addresses: all are in `Reply-To`.
- A `Reply-To` value that decodes to a line break and a further field: no line of the mail starts with that field.
- Ten long addresses: no line longer than 78 characters, and `net/mail` reads the field back as the ten addresses.
- The existing test `TestWrappedMailHeader` now expects nine fields, `Reply-To` among them.

<a id="t-02"></a>

### T-02: Plain mail from the site

**Prerequisites.** T-01.

**Outcome.** A plain mail comes from the site, with the poster in `Reply-To` and `X-Original-From` (US-02).

**Interface.** `moderators.Mail` takes the site's Path identity in addition to what it takes now. `internal/reader` passes `Settings.PathIdentity` with the moderator mail it prepares under the post lock.

**Acceptance criteria and tests:**

- In `mail_test.go`, for a plain mail:
  - `From` is `"Alice Example via ourside.example.com" <news@ourside.example.com>` for `From: Alice Example <alice@example.org>`, and uses the address as the name for `From: alice@example.org`.
  - A name with a quote and one with `ü` give a `From` that decodes to `<name> via <path-identity>` and has no raw 8-bit byte.
  - `Reply-To` follows T-01's rule; `X-Original-From` holds the post's `From` addresses.
  - A folded `From` (`From: Alice\r\n <alice@example.org>`), a post's own `Reply-To` and a post's own `X-Original-From` leave no trace in the mail.
  - A post whose `From` is `mail.from` is rewritten the same way.
  - Every other field, in its order, and the body are byte for byte those of the post; `To` is added only when the post has none.
- In `internal/reader`, the existing test of the mail the submitter gets checks, for a group set to plain, that `From` names the site's Path identity.

<a id="t-03"></a>

### T-03: Documentation

**Outcome.** The docs describe both forms as US-01 and US-02 define them (US-03).

**Changes:**

- `docs/handouts/moderators/approving.md`: Reply answers the poster in both forms; the example of a wrapped mail shows `Reply-To`; for plain mail, `X-Original-From` replaces `From` before publishing, beside removing the mail servers' fields, or the post shows the site as its author.
- `docs/handbook/07-groups.md`, "Wrapped or plain mail": the plain form as it is now, without the DMARC warning, with the moderator's step and a link to ADR 0002's reason in plain words.
- `docs/handbook/15-security.md` and `docs/handbook/17-troubleshooting.md`: no claim that plain mail goes out under a reader's `From`.
- `docs/reference/nntp-responses.md`, "Differences from INN": INN sends the poster's `From`, gonn's plain form the site's.

**Verification** (no tests for this ticket): read each page against the stories; `go test ./internal/publicdocs ./internal/handbooks` passes; `grep -rn "DMARC\|poster's .From" docs/` finds nothing that contradicts the new form.
