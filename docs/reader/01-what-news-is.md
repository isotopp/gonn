# What news is

News, or Usenet, is a system of discussion groups that is older than the web. Thousands of servers around the world pass the articles on to each other. Your account is on one of them, the site.

## Groups

Each discussion is in a **newsgroup**, or group. Its name says what it is about, from the general to the special, with dots between the parts:

| Group | About |
|---|---|
| `comp.lang.go` | Computers, programming languages, Go |
| `sci.math` | Science, mathematics |
| `local.test` | A group of this site only, for trying things out |

The first part is the **hierarchy**. `comp.*` stands for all groups below `comp`. The operator decides which groups the site carries, and which of them your account may read.

## Articles, threads and follow-ups

A post is an **article**. It has a few lines of headers, such as `From`, `Subject` and `Newsgroups`, and then the text.

An answer in the group is a **follow-up**. It names the articles it answers, and so a program can show them together as a **thread**: the first article and all answers to it, and the answers to those. An answer by mail goes to the author alone, and nobody else sees it.

## Crossposts

An article can be in several groups at once, a **crosspost**. There is one article, not one copy for each group: whoever reads it in one group need not read it again in the next. The `Newsgroups` header names all its groups.

An author who crossposts can ask that answers go to one group only. That is the `Followup-To` header. A good program, and the newsreader in the browser, follow it when you answer, and tell you so.

## Moderated groups

In a **moderated group**, a person, the moderator, reads each article before it appears. You post as usual, and the post goes to the moderator by mail. It appears when the moderator approves it. That can take days, and a moderator can also decline. [Moderated groups](03-writing.md#moderated-groups) says more.

## How news differs from mail and from a forum

| | News |
|---|---|
| **Many servers** | Your article goes from the site to its neighbours, and from there on, within minutes. Each server keeps its own copy. |
| **Nobody owns a group** | Nobody can close `comp.lang.go` for everybody, or delete an article on all servers. Each operator decides only what his own server carries, keeps and lets in. |
| **No taking back** | You can ask for an article to be removed, and many servers do it. But some do not, and some keep archives. Whoever has read it has read it: [Taking back](03-writing.md#taking-back). |
| **Everybody reads it** | An article is public. Write as if it were for ever, because it can be. |

## Why articles disappear

Each server keeps articles for a while, and then deletes the oldest to make room for new ones. How long depends on the site, and on the group: the operator can tell you. When an article is gone here, it may still be on other servers, and the other way round.

A program may still list an article that is gone. When you open it, the server answers that there is no such article. That is normal.

## Customs

News has its own manners. They are older than most of its readers, and people notice when somebody does not know them.

- **Read before you write.** Read a group for some days or weeks first. Many groups have a FAQ, a list of frequently asked questions with their answers. Look for it.
- **Choose the subject well.** It is what people decide by whether to read your article. "Question" says nothing; "Go: generics or interfaces for a small cache?" says it all. When the topic of a thread changes, change the subject, and add `(was: …)` with the old one.
- **Quote little, and answer below it.** Keep only the lines of the article you answer to, and write your answer below them. The lines you quote begin with `>`.
- **Plain text.** No HTML, and no attachments in groups for discussion.
- **Crosspost seldom.** Only when a topic really belongs in several groups. Then set `Followup-To` to one of them, so that the answers stay together.
- **Answer by mail** what concerns only the author.
- **Use your name**, or a name that stays the same. A mail address in `From` may be one that only collects answers to news, since addresses in articles attract spam.

The site may have rules of its own. The operator tells you those.
