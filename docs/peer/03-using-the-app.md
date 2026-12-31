# Using the app

The app has two views. **Statistics** shows [how your feed is doing](05-your-statistics.md). **Subscription**, which comes first and which this page is about, shows the two lists that [decide about your feed](01-how-your-feed-is-chosen.md) and their result, and lets you change one of the lists, your request.

**Help** at the top leads to this handbook. It opens a new tab, so what you have typed is still there.

## Sign in

1. Open the address from the operator, such as `https://news.example.net:8443/peers/`.
2. Enter **Peer name**, **Username** and **Password**, and choose **Sign in**.

The peer name is in small letters, and need not be the same as your username. Your browser must trust the site's certificate. If it warns you, ask the operator which certificate to expect before you go on: whoever pretends to be the site gets your password.

## Read the page

| On the page | What it is |
|---|---|
| **Requested groups** | Your request. You can edit it. |
| **Local operator limit** | What the operator allows you. If it says "No groups selected", nothing comes, whatever you ask for. |
| **Effective subscription** | The groups that come of the two. If it says "No matching carried groups", you get nothing at present. |

The list of groups can be long. It scrolls by itself.

Rarely, there is a line "Active request uses …" below your request. Then the operator has edited your request in the site's files and not put it into force yet, and the server works with the one that the line names. If you save, what you saved is in force.

## Change your request

1. Edit the text in **Requested groups**. It is one list of [patterns](02-patterns.md), and what you save replaces the whole list. To add a group, leave the rest as it is, and write a comma and the group at the end.
2. Choose **Save subscription**.
3. Wait for "Subscription saved." The change is now in force.
4. Look at **Effective subscription**. Is the new group there? If not, it is outside the limit, or the site does not carry it.

For example, to get `sci.math` besides the programming languages, change `comp.lang.*` to:

```text
comp.lang.*,sci.math
```

After saving, the list has `sci.math` as well as the three languages.

**To stop the feed for a while,** copy your request to a safe place, empty the field, and save. To take it up again, put the request back. Articles that reach the site in between do not come later. If you want to have them, ask the operator to pause the feed instead: the site then keeps them for you for some days.

## If somebody else was faster

You may read "The subscription changed while you were editing." instead. Your text is still in the field, and has not been saved. [What to do](04-when-something-does-not-work.md#the-subscription-changed-while-you-were-editing).

## Sign out

Choose **Sign out**. The app keeps your password only while the page is open, so closing or reloading the page signs you out too. What you typed and did not save is then gone.

## What the site notes

The operator can see:

- each change of your request, with the username, and what you asked for before and after;
- the first use of each management login in a day, from each address, for 90 days. Programs that use the API count too;
- failed logins, with the address, for 90 days, and with the username if it is one of a peer. If your news server feeds with a username that is none, the address goes after 30 days.

The site's log has the changes and the failed logins as well, for as long as the operator keeps it.
