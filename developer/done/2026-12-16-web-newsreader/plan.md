# The order of the two epics

Approved by the operator on 2026-12-16. Two epics belong together:

- **R**, the [reader interface](../2026-12-16-reader-interface/user-stories.md) in gonn: 15 stories.
- **W**, the [web newsreader](user-stories.md): 15 stories.

Story numbers below have the letter in front: R-03 is US-03 of the reader interface.

## In short

Build gonn's side first, but only as far as reading. Then build the app on it, while gonn gets the rest. The prototype comes before everything, since it costs little and can change the plan.

```mermaid
flowchart TB
    P["1 · Prototype<br/>W-01"]
    F["2 · Groundwork in gonn<br/>R-01 directory, R-02 paths<br/>R-03 one set of rules, R-04 decoding"]
    R["3 · Reading in gonn<br/>R-05 to R-10, R-14"]
    A["4a · The app for the desk<br/>W-02 to W-08"]
    B["4b · The rest in gonn<br/>R-11 rules, R-12 posting<br/>R-13 limits, R-15 docs"]
    U{"5 · You use it<br/>for a while"}
    C["6 · The app complete<br/>W-09 to W-15"]
    F --> R
    P --> A
    R --> A
    R --> B
    A --> U
    U --> C
    B --> C
```

## The steps

| Step | What | At its end |
|---|---|---|
| 1 | **W-01.** The prototype needs nothing from gonn. | You know whether people understand the flow, and choose the framework |
| 2 | **R-01, R-03** one after the other, since they touch the same files. **R-02** and **R-04** beside them. | Nothing new to see, but a tidy base. The peers' app is at `/peers/`. |
| 3 | **R-05**, then **R-06** and **R-10**; beside them **R-07, R-08, R-09**. **R-14** measures. | A whole visit to the news works with `curl`. The answers are documented with examples. **Epic R merges into `main` for the first time.** |
| 4a | **W-02 to W-08**, in this order for the first four. W-07 and W-08 can overlap. | A newsreader for daily use at a desk |
| 4b | **R-11, R-12, R-13, R-15**, at the same time as 4a: other files, other people or agents. | Epic R is finished, with its review and demo |
| 5 | A pause. You read your news with it. | Changes to the second half, if you want them |
| 6 | **W-09 to W-15.** W-10 to W-14 hardly depend on each other. | Epic W is finished |

Steps 1 and 2 can start at the same time.

## Why this order

- **The prototype first**, because the one risky idea is that a click selects. It is cheaper to find out before gonn's side and the app are built around it.
- **R-03 before any new interface.** It puts the access rules in one place. Done later, the rules would exist twice for a while, and that is how a hidden group leaks.
- **gonn before the app**, because the app is thin. Most of the thinking (threads, what is unread, decoding) is in gonn, and `curl` and tests can check it without a page.
- **Speed is measured in step 3**, not at the end. If a menu is too slow, the answer may change, and then the app should not exist yet.
- **Posting late.** Reading is useful without it, and who wants to post has another newsreader until then.
- **The app can start earlier** if you want to save time: as soon as the example answers of R-07 to R-10 are written down, it can be built against those. The risk is work done twice if the answers change.

## The container image

It stands as "Next" in [future work](../../future-work.md). It is independent, with one link: **R-01 and R-02 change the site directory, the names of settings and the paths**, all of which the image and its documentation would contain. So: step 2 first, then the image at any time, also beside steps 3 and 4.

## How it runs

By the usual workflow, for each epic: stories approved, then tickets approved, then one worktree for each ticket, a review, and a demo.

- Tickets for R come next, after the stories are approved. Tickets for W wait for the prototype, since it may change the stories.
- W-01 therefore runs before W has tickets, as an experiment of its own.
- R merges into `main` twice, after steps 3 and 4b. The app stays switched off by default, so `main` can be released at any time.
- W starts from `main` after the first merge of R.

## After that

Two epics wait in [future work](../../future-work.md): full-text search, which uses R-04's decoding, and registration of readers, which uses R-06's login.
