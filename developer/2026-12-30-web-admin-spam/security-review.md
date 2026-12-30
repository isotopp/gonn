# Security review: how articles are shown

By the author of T-03, on 2026-12-30: the pages `/spam/hits` and `/spam/hits/:message`, and the calls and actions behind them. The [code review](code-review.md) of the same day, by somebody else than the author, found two claims here that were wrong (S-3 and S-4). They are corrected. T-07 completes this file with the rest of the epic.

**No article that was tried ran, loaded or linked to anything.** Some could hide what they are until the code review (S-3, S-4). All four findings are of low rank and mended.

| | Rank | Finding | State |
|---|---|---|---|
| S-1 | low | Stacked marks above a letter covered the fields above, such as the sender | mended |
| S-2 | low | A header field that was cut within a character was decoded in the wrong character set | mended |
| S-3 | low | Blank letters and other characters that show nothing, such as U+3164, U+115F, U+034F, U+2800 and the variation selectors, were not marked, neither in articles nor in patterns | mended |
| S-4 | low | The question before a check drops showed its latest hits without marks for hidden characters | mended: it has the hits of the page |
| N-1 to N-6 | note | | left as they are |

## What stands between an article and the browser

1. **The daemon decodes.** `internal/articletext` makes text of the article. The browser gets no HTML, no raw article and no attachment, and there is no call that gives one.
2. **The daemon makes the text visible.** Control characters are left out or written as numbers. Those that turn the direction of writing, and those that nobody sees, are written as `[U+202E]` (`articletext.Visible`). That goes for all that Unicode says to ignore if it cannot be shown, and the blank of Braille. N-6 has the exceptions.
3. **The answer is JSON** with `nosniff`, `no-store` and the policy `default-src 'none'`. `<` and `>` are escaped in it.
4. **The page shows text nodes only,** each in a `<bdi>`, and writes hidden characters as numbers once more. It never uses `innerHTML`, and it makes no link from an article.
5. **The app's own policy** allows scripts and connections of its own origin only.

The size is limited: 256 KiB of text and 64 KiB of header, cut at a character. Only full accounts get the calls. Read-only accounts get 403.

## What was tried

| Article | Result |
|---|---|
| HTML with `<script>`, `onload`, `<style>`, `<iframe>`, `<form>` | Only its text is there |
| HTML with a tracking picture | Nothing loaded: headless Chrome made no request to another address |
| HTML with a link whose text names another site | Both addresses are there as text: `https://bank.example <http://evil.example/…>` |
| `<img src=x onerror=…>` in subject, groups and the name of an attachment | Shown as these characters |
| U+202E, U+2066, U+200B in sender, subject, text, header and file name, also encoded and as an HTML entity | Shown as `[U+202E]` and so on |
| U+3164, U+115F, U+1160, U+FFA0, U+034F, U+2800, and variation selectors after letters | Shown as `[U+3164]` and so on, since the code review |
| ESC and BEL sequences of a terminal | The control characters are gone |
| A file name with `../../` | Only the last part is shown |
| A Message-ID with `/`, `'` and `$` | The address of its page works, and the daemon gets it unchanged |
| 200 marks on one letter | They stay in their own field (S-1) |
| 200 letters without a space, a line of 3,000 | They break; nothing scrolls sideways at 375 px |
| A text above 256 KiB | Cut, with word that there is more |
| Answers that the daemon did not make safe (a test of the page alone) | The page marks the same characters as the daemon, and shows no markup. Both are tested with `internal/articletext/testdata/visible.json` |
| Filters such as `limit=0`, `--all` or with a line break | They stay the value of their field |

Tests: `TestAHostileArticleIsText`, `TestALongArticleIsCut` (`cmd/gonn`), `TestTheHitsOfTheSpamFilter` (`internal/adminapi`), `checkSpamOnTheWeb` (`tests`, a real daemon), `web/admin/src/pages/spam-hits.test.tsx`. The rows on marks, long lines, and requests to other addresses were looked at in Chrome and have no test.

## Patterns made from an article

A stranger chooses the text that "Make a rule" puts into a pattern. A character that kept its meaning could make a rule that drops far more than the operator sees.

`spamrules.Literal` escapes the text. Each character that nobody sees is written as its number, without the exceptions of N-6. `TestLiteralMeansExactlyItsText` tries each character that means something, and samples of the unseen ones. The pages show the pattern of a rule that way too, but the field in which it is typed has it as it is. `Filter.Traits` then compiles each pattern and searches the article with it, as the filter does, and leaves out what does not match. The link only fills in the form, and the operator sees the pattern before that.

## Notes

- **N-1.** An article with a text and an HTML part shows the text. Linked addresses offered for a rule can come from the HTML part, which the page does not show.
- **N-2.** The address of a link is what the filter's rules see. It can lack a last bracket: `http://a.example/?x=[1]` is seen as `http://a.example/?x=[1`. The pattern fits what the rules see.
- **N-3.** Letters that look like others, such as a Cyrillic `а`, are not marked.
- **N-4.** Stacked marks can still cover other lines of the same field, or of the same text.
- **N-5.** A rule that lets a sender through trusts a name that anybody can write. The link fills in the groups of the article, and the page says why.
- **N-6.** These stay unmarked in running text, since marks would make honest articles hard to read: the tab; U+200C and U+200D, which Persian, Indian scripts and emoji need; U+00AD; and one variation selector after a symbol, an emoji, a Chinese character or a Mongolian letter. So `cas<U+200D>ino` looks like `casino`, and a rule for `casino` does not fit it. In a pattern made from the article they are written out.
