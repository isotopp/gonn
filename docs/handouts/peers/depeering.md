# Ending a peering with \<site name>

*Operator: fill in the values in angle brackets and send this to the other site's administrator when either side wants to end the peering. The commands for your side are in [chapter 8 of the handbook](../../handbook/08-peers.md#removing-a-peer).*

---

This page describes how we end a news feed between our sites without losing articles either of us still wants, and what happens to articles in transit.

| | |
|---|---|
| Our site | `<site name>`, Path identity `<path identity>` |
| Contact | `<name, email, phone>` |
| Planned end | `<date and time, with time zone>` |

## Order of steps

Each site stops the feed it sends first, then removes the login it gave the other.

1. **Agree a date.** Give each other enough time to arrange other feeds for the groups you exchanged. We suggest `<two weeks>`.
2. **Find other feeds.** If you get groups only from us, arrange another source before the end date.
3. **Stop sending.** On the day, each site stops its outgoing feed to the other. Articles still queued are dropped, unless you prefer to wait until your queue for us is empty.
4. **Remove logins.** Each site removes the other's login. After this, connection attempts fail with an authentication error. Please remove our entry from your feed configuration so your server stops retrying. If our feed runs without a login, each site removes the other's address instead.
5. **Confirm.** Tell each other when both steps are done.

## What happens to articles

- Articles already transferred stay on the receiving site.
- Articles waiting in a queue when the feed stops are not sent, unless we agreed to wait until it is empty.
- We stop accepting articles from you when we remove your login. Articles you offer after that are not received.

## Pausing instead of ending

If the reason is temporary (maintenance, a move, a volume problem), we can pause the feed instead. We keep queuing articles for you for up to `<7 days>` and send them when we resume, in batches of up to an hour, the newest batch first. A paused incoming feed answers your login with `400 Inbound feed temporarily unavailable`; your server should retry later.

## Changing groups instead

To stop receiving only some groups from us, you do not need to end the peering. Change [your requested groups](../../peer/03-using-the-app.md#change-your-request), or ask us to.

---

## Operator's checklist

Keep this part. Do not send it.

- [ ] End date agreed: `________`
- [ ] Our readers and downstream peers will still get the groups from other feeds
- [ ] Outbound stopped: `gonn peer pause <peer> outbound`, then `gonn peer purge <peer>` and `gonn peer outbound remove <peer>`
- [ ] Inbound stopped: `gonn peer inbound remove <peer>`
- [ ] For a legacy peer, `gonn peer legacy outbound remove <peer>` and `gonn peer legacy inbound remove <peer>` instead. Do not leave its address in: a later owner could feed you.
- [ ] Peer's management logins removed: `gonn peer user list <peer>`, then `gonn peer user remove <peer> <username>` for each
- [ ] Peer removed with `gonn peer remove <peer>`, if it will not come back; this discards what is still queued for it, and its management logins too
- [ ] Monitoring and alerts for the peer removed
- [ ] Other side confirmed
