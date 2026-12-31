# Reading with a program

A newsreader program on your computer talks to the site in NNTP, the language of news servers. Every such program asks for the same few things. The values come from the operator; these are the examples of this handbook:

| The program asks for | Enter |
|---|---|
| Server, or "NNTP server" | `news.example.net` |
| Port | `563` |
| Encryption, "SSL" or "TLS" | SSL/TLS, sometimes called implicit TLS |
| Login, or "authentication" | Yes, always: username `alice` and your password |

**The site talks only in encrypted connections, and only after a login.** A program set to "no encryption", or without a login, cannot read or post anything; on the port for TLS it gets no answer at all. Some programs offer only **STARTTLS**, which encrypts a connection after it began. The site may have a second port for that; ask the operator.

**The program must say that it is a newsreader.** Other news servers use the same port to exchange articles with the site. A newsreader tells the site that it is one with the command `MODE READER`, and Thunderbird, tin, slrn and Pan do that on their own. A program that does not, such as a script of your own, cannot log in: even the right password gets `481 Authentication rejected`. A script sends `MODE READER` after the site's greeting and before the login; with Python's `nntplib`, pass `readermode=True`.

The program may warn about the site's certificate, the proof that the server is the site. Do not go on before you have asked the operator which certificate to expect: whoever pretends to be the site gets your password.

## Thunderbird

1. Choose **File**, **New**, **Newsgroup Account…**.
2. Enter **Your Name** and **Email Address** as you want them to appear on your posts. Everybody will see them: [What a post shows](03-writing.md#what-a-post-shows).
3. Enter `news.example.net` as the **Newsgroup Server**.
4. When the account is made, open its **Server Settings**. Set **Port** to `563` and **Connection security** to **SSL/TLS**. Tick **Always request authentication when connecting to this server**.
5. Right-click the account and choose **Subscribe…** to choose groups. Thunderbird asks for your username and password the first time.

The names are those of Thunderbird 162 in English.

## tin

tin is a newsreader for the terminal. It finds the password in the file `~/.newsauth`, which must be readable by you only. Each line is the server, the password and the username. These lines add one, and keep the password out of the history of your shell:

```sh
(umask 077; touch ~/.newsauth); chmod 600 ~/.newsauth
read -rs password                  # type the password, then Enter
printf '%s %s %s\n' news.example.net "$password" alice >> ~/.newsauth
unset password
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

**Before your first post, tell tin your name and address.** Without them, tin wrote the name of the computer's user and the name of the computer into `From`. After the first start, open `~/.tin/tinrc` in an editor, and set the line that begins with `mail_address=`:

```text
mail_address=Alice <alice@example.net>
```

tin then also writes a `Sender` header with your name as a user of the computer, and the computer's name. Everybody will see both: [What a post shows](03-writing.md#what-a-post-shows). To take back an article in tin, open it and press `D`.

**If tin answers `Option not enabled. Recompile with --with-nntps.`,** it was built without TLS, and cannot talk to the site. `tin -V` shows `-NNTPS_ABLE` then. The tin 2.6.6 of Homebrew for macOS is such a build. Install one with TLS, or use another program.

At the start, tin may say `Your server does not have Xref: in its XOVER information.` That is no error: tin then asks for that header in another way.

## Searching on the server

A program can let the site search for an article, so that it need not load all headers of a group first. It uses the command `XPAT`. The site looks for it in the headers, such as subject and author, **in one group at a time**. It does not search the text of articles.

In Thunderbird:

1. Right-click the group and choose **Search Messages…**, or choose it from **Edit**, **Find**.
2. Tick **Run search on server**.
3. Search for a word in **Subject** or **From**.

These names are also those of Thunderbird 162. We took them from the program, and did not try the search with this site.

The site answers `403 Too many searches at once; try again later` when a search waited ten seconds for others. You can run one at a time, and those in the browser count too. Wait a moment, and search again.

The same can happen when your program loads the headers or the numbers of more than 1,000 articles at once: `403 Too many large requests at once; try again later`. Try again, or let it load fewer.

The [newsreader in the browser](browser/06-finding.md#articles-in-all-groups) searches all groups at once.

## Other programs

Look for settings named "NNTP server", "SSL" or "TLS", and "authentication" or "login", and enter the values above.

## A program and the browser

If the site offers the [newsreader in the browser](browser/README.md), you can use it beside a program, with the same account. But each keeps its own record of what you read, and does not know the other's. An article that you read in the program is unread in the browser, and the other way round. The groups you chose are not shared either.

## When something does not work

| What you see | Why | What to do |
|---|---|---|
| The login is refused: `481 Authentication rejected`, or in tin `Authorization failed for user` | The username or the password is wrong, the account is disabled, or your address is locked out (below). The server does not say which. | Check both. Do not try again and again. |
| The login is refused with `481` although the password is right | The program did not send `MODE READER` first ([above](#reading-with-a-program)). | Look for a setting such as "send MODE READER", or use another program. The operator sees the cause in the site's log. |
| The login is refused: `400 Too many connections of this account` | Your programs have too many connections open at the same time, 16 with the usual settings. | Close a program, or let it use fewer connections. |
| The login worked, and you see no groups, or a group is missing: `411 No such newsgroup` | You see only the groups that the site carries **and** that your account may read. | Ask the operator. |
| A program connects, but cannot read anything: `483 Encryption required` or `480 Authentication required` | It does not encrypt, or does not log in. | Set SSL/TLS and the login as above. |
| A program connects and waits, and after some seconds the connection ends without a word from the site | It talks without encryption to the port for TLS. The site waits for encryption, and the program for a greeting. | Set SSL/TLS, or use the port for STARTTLS with STARTTLS. |
| An article is listed, but cannot be opened, `423 No article with that number`, or old articles are gone | The site [no longer keeps them](01-what-news-is.md#why-articles-disappear). | Nothing; it is normal. |

**Failed logins and the lockout.** The site counts failed logins from each internet address, and for each username, to stop those who guess passwords. With its usual settings, after 5 failures each further login waits, at first a second, then longer, up to half a minute. That holds for the address, and for the username from any address. After 20 failures, of which at most 5 count for each username, every login from that address is refused for a quarter of an hour, even with the right password; a username is never refused this way. A login that works takes back the failures of its own username, and 10 minutes without a failure end the count. This holds for programs and the browser together, and for everybody who shares your address, such as all of an office or a mobile network. So programs that keep trying old passwords can lock out your colleagues too. Stop it, and correct the password. The operator can tell you the numbers of the site.
