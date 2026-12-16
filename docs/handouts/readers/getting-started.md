# Reading news on <site name>

*Operator: fill in the values in angle brackets, delete the rows that do not apply, and send this to new readers. Send the password separately. See [chapter 10 of the handbook](../../handbook/10-readers.md).*

---

You have an account on `<site name>`'s news server. Usenet is a worldwide system of discussion groups called newsgroups. You read and post with a program called a newsreader.

## Your account

| | |
|---|---|
| News server | `<host name>` |
| Port, secure (TLS) | `<563>`; choose "SSL/TLS" in your newsreader |
| Port, STARTTLS | `<119>`; choose "STARTTLS" |
| Username | `<username>` |
| Password | sent to you separately |
| Groups you can read | `<for example: comp.*, sci.*, local.*>` |
| Help | `<contact>` |

The server accepts only encrypted connections, and only after you log in. If your newsreader offers "no encryption", it will not work.

## Setting up a newsreader

Every newsreader asks for the same things: the server name, the port, the type of encryption, and that the server requires a login (sometimes called "authentication"). Enter the values above.

### Thunderbird

1. Open **Account Settings**, then **Account Actions**, **Add Other Account**, and choose **Newsgroup account**.
2. Enter your name and email address as you want them to appear on your posts.
3. Enter `<host name>` as the newsgroup server.
4. When the account is created, open its **Server Settings**. Set **Port** to `<563>` and **Connection security** to **SSL/TLS**. Tick **Always request authentication when connecting to this server**.
5. Right-click the account and choose **Subscribe** to pick groups. Thunderbird asks for your username and password the first time.

### tin

Put your login in `~/.newsauth`, readable only by you:

```sh
printf '%s %s %s\n' '<host name>' '<password>' '<username>' > ~/.newsauth
chmod 600 ~/.newsauth
```

Then start tin with TLS and login:

```sh
tin -r -g <host name> -p <563> -T -A
```

If tin answers `Option not enabled. Recompile with --with-nntps.`, your tin was built without TLS. Install one with it, or use another newsreader.

### Other newsreaders

Look for settings named "NNTP server", "SSL" or "TLS", and "authentication" or "login". Use port `<563>` with SSL/TLS. If your newsreader only offers STARTTLS, use port `<119>`.

### If your login is refused

Check the username and password. After several wrong passwords, the server answers more slowly, and after many it refuses every login from your address for a while, even with the right password. Wait a quarter of an hour, or ask `<contact>`. Everyone who shares your internet address, for example on the same office or mobile network, is refused too, so fix a newsreader that keeps trying a wrong password.

## Finding groups

Your newsreader shows the groups you can read when you subscribe. You see only groups that this server carries **and** that your account allows. If a group you expect is missing, the server may not carry it, or your account may not include it; ask `<contact>`.

Some newsreaders can "check for new groups". They then show the groups added since the last check, if your account may read them.

## Old articles

The server keeps articles for a limited time, roughly `<retention, e.g. 30 days for text groups>`. Older articles disappear, even if your newsreader still lists them. This is normal.

## Posting

Before you post, please read [Posting on <site name>](posting.md). It explains the rules and what a post reveals about you.
