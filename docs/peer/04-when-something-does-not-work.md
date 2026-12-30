# When something does not work

## Messages while signing in

| Message | Why | What to do |
|---|---|---|
| "Enter a valid peer name." | A peer name has small letters, digits, dots, hyphens and underscores, and begins with a letter or a digit. | Copy it from the operator's mail. |
| "The username or password was rejected." | One of the two is wrong, or the login no longer exists. The server does not say which. | Check both, but [do not try again and again](#failed-logins-and-the-lockout). |
| "This login cannot access that peer." | The login is right, but belongs to another peer name. | Correct the peer name. |
| "Too many failed logins from your address. …" | Your address is [locked out](#failed-logins-and-the-lockout). | Wait as long as the message says. |

## Messages while saving and reloading

| Message | Why | What to do |
|---|---|---|
| `requested groups: invalid group pattern "comp*"` | The server does not understand the pattern in quotes. `""` stands for a comma with nothing before or after it. | Correct it ([Patterns](02-patterns.md)). Nothing was saved. |
| "The requested patterns are too long." | The request has more than 64 KiB. | Replace lists of single groups by a pattern for their hierarchy. |
| "The subscription changed while you were editing. …" | [See below.](#the-subscription-changed-while-you-were-editing) | |
| "Your login is no longer active. Sign in again." | The password was changed, or the login removed. | Sign in with the new password, or ask the operator. What you typed is gone. |

## Messages at any time

| Message | Why | What to do |
|---|---|---|
| "The server is busy. Try again in a moment." | Too many logins at once, or the server is being stopped. | Try again after a minute. |
| "… The server is busy, or slows down logins after failed ones. This can take a minute." | No error: the app is waiting. | Wait too. |
| "The server did not answer in time. Try again in a minute." | No answer within a minute. | Try again. If you were saving, the change may have been made all the same: see below. |
| "Could not reach the subscription service. Check the connection and try again." | Your network, a firewall, or the server. | The same. If other sites work, write to the operator. |
| "The server could not process the subscription." | An error on the server, or the app was switched off. | Try again later, then write to the operator, with the time. |
| "The server could not read the statistics." | The same, only for the [statistics](05-your-statistics.md). The subscription still works. | The same. |
| "The server returned an invalid subscription." or "… invalid statistics." | Something between you and the site changed the answer, such as a proxy. | Try from another network, then write to the operator. |
| "Enable JavaScript to edit peer subscriptions." | The app needs JavaScript. | Allow it for this site, or use the [interface for programs](client/README.md). |

**If an answer to saving got lost,** choose **Save subscription** again. If the first attempt was made, you now read that the subscription changed. Choose **Reload subscription**, and you see your own text.

## The subscription changed while you were editing

The server saves a change only if what you saw when you began is still true. It refuses when, in the meantime:

- a colleague, or a program of yours, has saved another request,
- the operator has changed the limit, or your request,
- the operator has added or removed a group that your lists select. Then nobody has touched your request at all.

Your text is still in the field, and you cannot save it. Do this:

1. **Copy your text** to another window. The next step replaces it.
2. Choose **Reload subscription**. You see the request and the limit as they are now.
3. Make your change again, *in the request that you see now*. If you put in your whole old text instead, you undo what your colleague did.
4. Save.

## Failed logins and the lockout

The server counts failed logins from each address, to stop those who guess passwords. With its usual settings:

- After 5 failed logins, each further one has to wait, at first a second, then longer, up to 30 seconds. Several with the same username then wait for each other. Over NNTP only two of them do, and the others get `400 Authentication temporarily unavailable`: try those again later.
- After 20, the address is **locked out for 15 minutes**. Then even the right password is refused. Of the failures of one username, only 5 count for this.

A login that succeeds takes back the failures of its own username, and not those of others. Without a further failure, the count ends after 10 minutes. The operator can choose [other numbers](../reference/environment.md#login-failures).

**This affects everything at your address**: the app, programs, newsreaders that use the site, and your news server when it logs in there to send news. Behind a router that gives all of you one public address, that is the whole network. The other way round, programs with old passwords can lock you out of the app if they use several usernames, and one alone makes you wait. So if a login fails twice, stop and look for the reason. If you are locked out again and again, look for programs that still have an old password.

## Articles are missing

Look at **Effective subscription** in the app first.

| What you see | Why |
|---|---|
| The group is not in the list | It is outside the [limit](01-how-your-feed-is-chosen.md#what-the-app-shows-as-the-result), not in your request, or the site does not carry it. An exclusion may [win over your pattern](02-patterns.md#which-pattern-wins). |
| It is in the list, and only older articles are missing | A change is [for new articles only](01-how-your-feed-is-chosen.md#a-change-is-for-new-articles). |
| It is in the list, and nothing comes at all | There may be nothing new in it. Otherwise look at your own server: does it carry the group, and does it accept the site's connection? **Statistics** in the app shows whether the feed is paused, whether [articles wait for you](05-your-statistics.md#many-articles-wait), and whether [your server refuses them](05-your-statistics.md#many-articles-are-refused). |

You also get no articles that have been at your site before. The site sees that from the `Path` header, and does not send back what came from you.

If you get articles in groups that you did not ask for, they are [crossposts](01-how-your-feed-is-chosen.md#crossposts).

## What only the operator can do

- Widen or narrow the limit.
- Carry a further group.
- Pause your feed and keep the articles meanwhile. The app shows under **Statistics** that a feed is paused.
- Discard articles that are waiting for you.
- Give you a new password, or a further login.
- End an address's lockout before its time, by a restart of the server.
- End the peering. [How both sides do it](../handouts/peers/depeering.md).
