# Reading with a program

A newsreader program on your computer talks to the site in NNTP, the language of news servers. Every such program asks for the same few things. The values come from the operator; these are the examples of this handbook:

| The program asks for | Enter |
|---|---|
| Server, or "NNTP server" | `news.example.net` |
| Port | `563` |
| Encryption, "SSL" or "TLS" | SSL/TLS, sometimes called implicit TLS |
| Login, or "authentication" | Yes, always: username `alice` and your password |

**The site talks only in encrypted connections, and only after a login.** A program set to "no encryption", or without a login, connects, but cannot read or post anything. Some programs offer only **STARTTLS**, which encrypts a connection after it began. The site may have a second port for that; ask the operator.

The program may warn about the site's certificate, the proof that the server is the site. Do not go on before you have asked the operator which certificate to expect: whoever pretends to be the site gets your password.

## Thunderbird

1. Open **Account Settings**, then **Account Actions**, **Add Other Account**, and choose **Newsgroup account**.
2. Enter your name and mail address as you want them to appear on your posts. Everybody will see them: [What a post shows](03-writing.md#what-a-post-shows).
3. Enter `news.example.net` as the newsgroup server.
4. When the account is made, open its **Server Settings**. Set **Port** to `563` and **Connection security** to **SSL/TLS**. Tick **Always request authentication when connecting to this server**.
5. Right-click the account and choose **Subscribe** to choose groups. Thunderbird asks for your username and password the first time.

## tin

tin is a newsreader for the terminal. It finds the password in the file `~/.newsauth`, which must be readable by you only. Each line is the server, the password and the username:

```sh
printf '%s %s %s\n' 'news.example.net' '<password>' 'alice' > ~/.newsauth
chmod 600 ~/.newsauth
```

Start it with `-r` for a server, `-T` for TLS and `-A` for the login:

```sh
tin -r -g news.example.net -p 563 -T -A
```

At the first start you have no groups yet:

1. Press `y`. tin shows all groups that you may read.
2. Move to a group with the arrow keys, and press `s` to subscribe to it. `S` takes a pattern, such as `comp.lang.*`.
3. Press `y` again to see only your groups.
4. Enter opens a group, and Enter again an article. Space goes on, `q` goes back, and `h` shows the keys of each screen. `Q` ends tin.

tin keeps your groups and what you read in `~/.newsrc`.

**If tin answers `Option not enabled. Recompile with --with-nntps.`,** it was built without TLS, and cannot talk to the site. `tin -V` shows `-NNTPS_ABLE` then. The tin 2.6.6 of Homebrew for macOS is such a build. Install one with TLS, or use another program.

At the start, tin may say `Your server does not have Xref: in its XOVER information.` That is no error: tin then asks for that header in another way.

## Other programs

Look for settings named "NNTP server", "SSL" or "TLS", and "authentication" or "login", and enter the values above.

## A program and the browser

If the site offers the [newsreader in the browser](browser/README.md), you can use it beside a program, with the same account. But each keeps its own record of what you read, and does not know the other's. An article that you read in the program is unread in the browser, and the other way round. The groups you chose are not shared either.

## When something does not work

| What you see | Why | What to do |
|---|---|---|
| The login is refused: `481 Authentication rejected`, or in tin `Authorization failed for user` | The username or the password is wrong, the account is disabled, or your address is locked out (below). The server does not say which. | Check both. Do not try again and again. |
| The login worked, and you see no groups, or a group is missing: `411 No such newsgroup` | You see only the groups that the site carries **and** that your account may read. | Ask the operator. |
| A program connects, but cannot read anything: `483 Encryption required` or `480 Authentication required` | It does not encrypt, or does not log in. | Set SSL/TLS and the login as above. |
| An article is listed, but cannot be opened, `423 No article with that number`, or old articles are gone | The site [no longer keeps them](01-what-news-is.md#why-articles-disappear). | Nothing; it is normal. |

**Failed logins and the lockout.** The site counts failed logins from each internet address, to stop those who guess passwords. With its usual settings, after 5 failures each further login waits, at first a second, then longer, up to half a minute. After 20, every login from that address is refused for a quarter of an hour, even with the right password. A login that works sets the count back. This holds for programs and the browser together, and for everybody who shares your address, such as all of an office or a mobile network. So a program that keeps trying an old password locks out your colleagues too. Stop it, and correct the password. The operator can tell you the numbers of the site.
