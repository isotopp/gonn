# gonn future work

The list is ordered by the earliest relevant stage, then by dependency or likely operational need within that stage. Entries document postponed work and the condition that would bring it back into planning. See the [approved user stories](user-stories.md) for the current scope.

## After the initial transit release

1. **Client-certificate authentication for transit.** Revisit when a peer needs it. A possible workflow exports a public peer identity, imports it under a configured peer name, and supports rotation and revocation while keeping private keys local.
2. **Source-IP peer admission.** Consider only if a real interoperability partner requires it and the operator agrees that it satisfies the site's authenticated admission policy. The initial INN fixture uses passwords and a TLS tunnel on the INN side.
3. **Subscription coverage explorer.** Show which groups match requested and effective patterns and let a peer look up whether a group qualifies. The first app handles viewing and editing the subscription.
4. **Web review of group control messages.** Consider a site-operator view for pending `newgroup` and `rmgroup` actions after the local command workflow is in use.
5. **Automatic approval of authenticated group controls.** Revisit when an applicable signing and authorization standard is available. Manual review remains the current workflow.
6. **Age-based expiry for active cycbuffs.** Decide whether to honor the parsed `Expires` timestamp and whether active buffers should have age limits alongside wraparound. The posting-age rule for retired buffers is part of the initial transit stage.
7. **External identity providers.** Revisit when a deployment needs federation. Preserve the separate permissions for peer management, transit, and NNRP.
8. **Replicated article storage.** Revisit only if one site needs its storage replicated across machines. NATS JetStream was examined and not adopted; the [ADR](../2026-12-13-nats-jetstream-storage/adr/0001-no-jetstream-article-storage.md) records why, and the conditions for trying it as an optional backend.

## After the initial reader release

9. **Exact lookup of long indexed headers.** Add a full-value digest if exact subject or author lookups justify it. First establish the requested search behavior, including whether comparisons are byte-exact or operate on decoded values.

## After the initial posting release

10. **Submission to moderated groups.** Define the workflow for submitting an article addressed to a single moderated group, including moderator handoff, approval, and failure reporting. The current decision is to reject crossposts that include a moderated destination.

## Epic closeout

11. **Retire the INN reference material.** When the gonn epic carries the behavior and terminology still needed, remove the old `developer/2026-11-27-inn-behavior/` epic and `developer/GLOSSARY.md`. Confirm that no remaining planning artifact depends on either before removal.
