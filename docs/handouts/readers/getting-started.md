# Reading news on \<site name>

*Operator: fill in the values in angle brackets, delete the rows and paragraphs that do not apply, and send this to new readers. Send the password separately. See [chapter 10 of the handbook](../../handbook/10-readers.md).*

---

You have an account on `<site name>`'s news server. Usenet is a worldwide system of discussion groups called newsgroups. You read and post with a program called a newsreader.

*Operator: keep the next sentence only if you offer the web interface.*

You can also [read in your browser](#the-newsreader-in-your-browser), without a program.

## Your account

| | |
|---|---|
| News server | `<host name>` |
| Port, secure (TLS) | `<563>`; choose "SSL/TLS" in your newsreader |
| Port, STARTTLS | `<119>`; choose "STARTTLS" |
| Username | `<username>` |
| Password | sent to you separately |
| Newsreader in the browser | `<https://news.example.net:8443/readers/>` |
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

## The newsreader in your browser

*Operator: keep this section only if you offer the web interface.*

Open `<https://news.example.net:8443/readers/>` and log in with the username and password above. It needs no program, works on a computer and on a phone, and remembers what you have read for all your devices. You can use it beside a newsreader program, but the two do not know what you read in the other.

The server keeps what you read there, and we could look at it. [What the operator can see](#what-the-operator-can-see) says more.

At the first visit, choose the groups you want to read. The first menu explains itself in three short steps. From then on, one key is nearly enough, **Space**:

1. The menu of a group shows its unread threads, each with a letter. Press the letter of a thread, or click it, to select it. Space shows the next page.
2. After the last page, Space opens the articles you selected, one screen after the other.
3. After the last article, Space goes to the next group.

**What you pass over counts as read.** Everything you saw in the menu and did not select is gone the next time. If that was a mistake, click **Undo** in the message, or press `Ctrl`+`Z` (`Cmd`+`Z` on a Mac). It takes back up to ten steps. If you leave a group early with `Shift`+`N`, this holds for the pages that you left with Space, but not for the one on the screen. Under **Settings** you can keep what you pass over unread.

| Key | What it does |
|---|---|
| `?` | Shows all keys. Each is also a button there. |
| `→` | Opens a thread, or shows an article without selecting it |
| `n`, `p` | Next and previous article |
| `k` | Skips the rest of the thread |
| `=` | Back to the menu |
| `Shift`+`G` | Goes to a group by its name |
| `l`, `Shift`+`L` | Keeps the article you read for later, and shows what you kept |
| `/` | Finds threads of the menu by subject or author |
| `Shift`+`K` | Makes a rule: always hide, or always select, a thread, a subject or an author |
| `Shift`+`F` | Answers in the group |
| `Shift`+`W` | Begins a new thread |
| `Shift`+`R` | Answers the author by mail, in your mail program |

On a phone, the same is behind the buttons, the three dots of a row, and **More**.

**Posting.** Before your first post, the app asks for the name and the mail address that everybody will see. If a post fails, your text stays. It also stays if you close the page, in this browser only, until you post it, discard it, or log out. While you read an article of your own, **Take it back** [cancels](cancel-and-supersede.md) it. The rules are those for [all posts](posting.md).

**After a holiday.** If a group has more than 500 unread articles, the app asks what you still want to see. **Catch up**, below your groups, asks for all groups at once. You can undo both.

If you use a screen reader or speak to your computer, single letters as keys may get in your way. You can turn them off under **Settings**.

If the connection breaks, go on reading what is loaded. The app remembers what you read and tells the server later, as long as you leave the page open.

## Finding groups

Your newsreader shows the groups you can read when you subscribe. You see only groups that this server carries **and** that your account allows. If a group you expect is missing, the server may not carry it, or your account may not include it; ask `<contact>`.

Some newsreaders can "check for new groups". They then show the groups added since the last check, if your account may read them.

## Old articles

The server keeps articles for a limited time, roughly `<retention, e.g. 30 days for text groups>`. Older articles disappear, even if your newsreader still lists them. This is normal.

## What the operator can see

We run the server, so we can see some of what you do here:

- **Your posts.** Everybody can read them, and they [name your internet address](posting.md#what-your-post-reveals). For `<30 days>` the server also knows which account made which post.
- **Failed logins**, with the name and the internet address. Successful ones are not recorded.
- **What you read:** with a newsreader program, the server keeps no record of it. The list of what you have read is on your own computer.

*Operator: keep the next paragraph only if you offer the web interface.*

If you use the **web interface**, the server keeps your data so that all your devices show the same: the groups you subscribe to, which articles you have read, selected or kept for later, your rules, the name and address you post with, your other settings, which posts are yours, and when your devices were last used. We can see all of this. We look at it only when we have to repair something. It is deleted with your account, and from our backups after `<30 days>`. `<Our web server also writes down which address asked for which article, and keeps that for 7 days.>`

We can also set a new password for your account, for example when you have forgotten yours. We cannot see your password.

**If you lose a device** that is logged in to the web interface, write to `<contact>`. We then give you a new password, which logs out all your devices.

## Posting

Before you post, please read [Posting on \<site name>](posting.md). It explains the rules and what a post reveals about you.
