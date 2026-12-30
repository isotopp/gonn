# Your news feed from \<site name>

*Operator: fill in the values in angle brackets and send this to a downstream peer together with a management login (sent separately). If you use a certificate that is not from a public authority, send its `cert.pem` too. See [chapter 9 of the handbook](../../handbook/09-subscriptions.md#letting-the-peer-manage-its-own-request).*

---

`<site name>` sends your site Usenet articles. You choose yourself which groups you get, within a limit that we set. You can do that in a web page, or with a program. The web page also shows how your feed is doing.

| | |
|---|---|
| Web page | `https://<host>:<port>/peers/` |
| Address for programs | `https://<host>:<port>/peers/api/v1/<your peer name>/subscription` |
| Your peer name | `<your peer name>` |
| Username | `<username>` (the password is sent separately) |
| Contact | `<name, email>` |

These pages explain the rest. They are on our server, and need no login:

- **How to choose your groups**: `https://<host>:<port>/handbooks/peer/`, or **Help** in the web page. It also says what to do when something does not work.
- **How to do it with a script or a program**: `https://<host>:<port>/handbooks/peer/client/`.

Write to the contact above if you want groups that our limit does not allow, if you need a new password, or if you want to pause or [end the feed](depeering.md).
