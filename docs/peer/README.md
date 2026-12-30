# Your news feed from a gonn site

This handbook is for administrators of sites that get their news from a site with gonn, a Usenet news server. You choose yourself which groups that site sends you: in its app for peers, or with a program of your own. The app also shows how your feed is doing. You need not run gonn, or know it.

In this handbook, **the site** is the one that sends you news, and **the operator** is the person who runs it.

## What you need

The operator gives you:

| | Example in this handbook |
|---|---|
| The address of the app | `https://news.example.net:8443/peers/` |
| Your peer name, by which the site knows you | `downstream.example.com` |
| A username and a password | `downstream-admin` |

Two kinds of login work:

- **A management login**, which the operator made for this purpose. It can see and change your choice of groups, and see the statistics, and nothing else.
- **The login of your news server**, if you also feed the site. It is the one that your server sends with `AUTHINFO`. If your server feeds the site without a login, ask for a management login.

Give a management login to colleagues, and to programs. The login of your news server lets its owner send news in your name. Ask the operator if you have only that one.

Each login belongs to one peer. With it you reach your own feed only.

## Read on

| You want to | Read |
|---|---|
| Know who decides what you get | [How your feed is chosen](01-how-your-feed-is-chosen.md) |
| Write down the groups you want | [Patterns](02-patterns.md) |
| See your feed, and change it | [Using the app](03-using-the-app.md) |
| See how your feed is doing, and what to do if articles pile up | [Your statistics](05-your-statistics.md) |
| Find out what a message means, or why articles are missing | [When something does not work](04-when-something-does-not-work.md) |
| Do the same with a script, or from cron | [Client guide](client/README.md) |

## What is not here

This handbook is about the choice of groups and the state of your feed. For the articles themselves, the operators' pages have what the other side needs to know as well:

- [Peering request](../handouts/peers/peering-request.md): what two sites tell each other before news flows.
- [Peering from INN](../handouts/peers/inn-peer.md): the steps on an INN site, with stunnel.
- [Peering from INN without TLS](../handouts/peers/inn-legacy-peer.md): fewer steps, for sites that cannot run stunnel, and what you give up. Ask the operator first.
- [NNTP responses](../reference/nntp-responses.md): what the site answers when your server offers it articles.
- [Ending a peering](../handouts/peers/depeering.md): the order of steps on both sides.
- [Glossary](../reference/glossary.md): the terms.
