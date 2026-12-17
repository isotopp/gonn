# How your feed is chosen

Two lists of groups decide what you get. Both are written as [patterns](02-patterns.md), such as `comp.*` for everything below `comp`.

| List | In the app | Who changes it | Example |
|---|---|---|---|
| **The limit** | Local operator limit | The operator | `comp.*,sci.*,!comp.binaries.*` |
| **Your request** | Requested groups | You, or the operator for you | `comp.lang.*` |

**You get an article if at least one of its groups is in both lists.** So the limit says what you may have, and the request what you want of it. Both are empty at the start, and an empty list selects nothing: a new feed is silent until both are set.

In the example, the operator is willing to send everything below `comp` and `sci`, but no binaries. You asked for the programming languages. You get these, and nothing from `sci`, although you could.

## What the app shows as the result

Below **Effective subscription** the app lists the groups that are in both lists *and* that the site carries. With the example:

```text
comp.lang.c
comp.lang.go
comp.lang.python
```

A group in your request may be missing there for two reasons:

- **It is outside the limit.** It may stay in your request, where it does nothing. When the operator widens the limit, its articles start to come, and you need not ask again.
- **The site does not carry it.** Then it has no articles to send you. When the operator adds the group, and both lists select it, it appears.

## Crossposts

An article can be in several groups. It comes to you whole, with all its groups in the `Newsgroups` header, if one of them is in both lists. That has two effects that surprise people:

- **You get articles in groups that you did not ask for,** and that the list does not show. An article in both `comp.lang.c` and `alt.test` comes for the sake of `comp.lang.c`.
- **An exclusion keeps out groups, not articles.** With the request `comp.*,!comp.binaries.*`, an article in `comp.misc` and `comp.binaries.misc` still comes, for the sake of `comp.misc`.

Your own server decides in which groups it shows such an article.

## A change is for new articles

The site decides about each article once, when it arrives there. A change works at once, for the articles that arrive from then on:

- **If you add a group,** you do not get the articles that the site has already.
- **If you take a group away,** articles that were already waiting to be sent to you still come. If these are many, ask the operator to discard them.
