# 0001 · Versions of interfaces and apps

Status: accepted by the operator on 2026-12-17, with the [user stories](../user-stories.md).

## Context

gonn serves two JSON interfaces over HTTPS, `/peers/api/v1/` and `/readers/api/v1/`, and two web apps, `/peers/` and `/readers/`. The interfaces have a version in the path, but nothing says when it changes. The apps have none.

## Decision

1. Each interface and each app has its own version, a whole number in its path: `/peers/api/v1/`, `/peers/v1/`. They change separately.
2. **An additive change keeps the version.** Any other change needs a new one.
3. **A new version needs the operator's approval** before it is built, in the stories or tickets of its epic. So does the removal of an old one.
4. Until it is removed, an old version works as before beside the new one.
5. `/metrics` has no version. Its format belongs to Prometheus.

| Additive | Not additive |
|---|---|
| A new call | Removing or renaming a call, a field or an error `code` |
| A new field in an answer | Another type, unit or meaning of a field |
| A new field in a request that may be left out, where leaving it out means what it did before | A new field that a request must have |
| A new error `code` for a case that could not occur before | Another status or `code` for an existing case |
| A higher limit | A lower limit, or refusing what was accepted |

Clients must therefore ignore fields they do not know in answers. gonn goes on refusing unknown fields in requests.

A correction that makes gonn do what its reference page says is not a change of the interface. If a security problem can be closed only by a change that is not additive, the operator decides whether the old version goes at once.

**Apps.** People use an app, not programs, so the table does not apply. An app gets a new version when the operator wants the old one to stay available beside it, for example during a rewrite. All other work on an app keeps its version.

## Consequences

- A new version costs upkeep of two, so it should be rare.
- The unversioned addresses `/peers/` and `/readers/` lead to the current version of the app. Links and bookmarks should use them.
- All versions have one web address, and so share the session cookie, whose path is `/readers/`.
