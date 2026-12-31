# Review of the security advisories: plan

**Question:** what in the reports of an outsider is true, what did our own review miss, and what do we do about it?

On 2026-12-30 the GitHub user [`go-while`](https://github.com/go-while) reported the results of a static analysis of v0.10.0: 16 findings, **F-01 to F-16**, five of them as private advisories on GitHub.

## How

- **A claim is checked, not believed.** Each numbered part is read in the code and tried where it can be.
- **Against two versions:** v0.10.0, since the reporter saw that one, and `work/security` at `4d9ec1bf`, which has most fixes of the [security review](../2026-12-30-security-review/findings.md).
- **Against our findings:** covered and fixed, covered in part, or new.
- **The findings keep the reporter's numbers,** so that an answer can name them. Ranks are ours, by the measure of the [security review](../2026-12-30-security-review/plan.md#this-review), and may differ from the reporter's.
- Three people check: articles, NNTP and peers, logins and the web.

**The reporter gets credit** (the operator, 2026-12-30) in the changelog and in each advisory. This also holds for what our own review had found before, since the reports came independently.

## Done when

- F-01 to F-16 have a result for each part, with evidence.
- What is new and worth it has a story and a ticket. What is not has a reason.
