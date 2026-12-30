# 0005 · Only an admin clears failed logins of admins

Status: accepted, 2026-12-30. It adds an exception for the new logins of admins to decision 4 of [ADR 0001 of the first security review](../../2026-12-13-security-review/adr/0001-login-throttling-and-control-review.md), which stays as it is for all others. An [amendment of that ADR](../../2026-12-13-security-review/adr/0001-login-throttling-and-control-review.md#amendment-of-2026-12-30-what-a-success-clears) of the same day changed the rule for all others: there too, a login clears only its own name.

## Context

gonn locks an address out after 20 failed logins, and a successful login clears the count. All services share it. So somebody with a login of their own, such as a reader, could guess the password of an admin without end and log in now and then to begin anew. The [security review](../security-review.md#s-1) did so. The password of an admin is worth more than any other here: its session changes the whole site.

## Decision

**A failed login at the admin interface stays in the count of its address until the same admin logs in from there,** or the count ends by itself. If the failures were for several admins, no login clears them. The logins of readers and peers go on clearing each other's failures.

## Consequences

- From one address, guessing at admins ends after 20 attempts, whatever other logins the guesser has.
- If an admin mistypes the password again and again and then gives up, others behind the same address are closer to the lockout for ten minutes. Their own logins no longer help against that.
- Who has a reader's login can still guess the passwords of other readers and of peers from one address without a lockout. That was so before. The log has each attempt, for fail2ban.
