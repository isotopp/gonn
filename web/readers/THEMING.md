# Themes for the newsreader

A theme is a style sheet that comes after the app's own. There is no switch for themes yet; this page says what a theme may rely on. The admin app has the same `theme.css`, and the rules for bars, buttons, fields and dialogs in [`controls.css`](../shared/styles/controls.css).

- It sets the custom properties of [`theme.css`](../shared/styles/theme.css) again. That is enough for other colours, fonts, sizes and distances.
- It selects by the classes and ids below for anything else. The app's own rules select by one or two classes, and a state such as `:hover` counts as one. So a rule of the theme with the same classes wins.
- It must not rely on the names of elements, their order or their nesting.

Light and dark are two sets of values for the same names. The app always follows the system, also when that changes while the page is open. A theme for both sets its colours twice, the second time in `@media (prefers-color-scheme: dark)`.

A name on this page stays. A test fails when one is gone from the app, and when the app has a custom property or a class that is not here.

## Custom properties

| Name | For |
|---|---|
| `--color-page`, `--color-panel` | The background of the page, and of bars, dialogs and fields |
| `--color-text`, `--color-text-quiet` | Text, and text that matters less |
| `--color-line`, `--color-field-line` | Lines that separate, and the frames of fields and buttons |
| `--color-hover`, `--color-selected` | The background under the mouse, and of selected rows |
| `--color-accent`, `--color-on-accent` | The main button, marks and the focus, and text on them |
| `--color-quote-1`, `--color-quote-2`, `--color-quote-3` | The marks of the levels of a quotation |
| `--color-error` | Text of errors |
| `--color-warning` | Warnings in the admin app. The newsreader does not use it. |
| `--color-message`, `--color-on-message` | The message at the bottom, and its text |
| `--color-backdrop` | What dims the page behind a dialog |
| `--font-text`, `--font-article`, `--font-code` | The app, the text of articles, and the names of keys and the labels of threads |
| `--text-tiny`, `--text-small`, `--text-normal`, `--text-title`, `--text-heading`, `--text-symbol` | Sizes of text |
| `--line-normal`, `--line-tight`, `--line-article` | Heights of lines |
| `--weight-strong` | The weight of strong text |
| `--space-1` to `--space-6` | Distances, from small to large |
| `--space-message` | The distance of a message from the bottom |
| `--radius-small`, `--radius`, `--radius-large` | Round corners |
| `--border`, `--border-strong`, `--focus` | The width of lines, of the mark of a quotation, and of the focus |
| `--row-height` | The height of a row in the menu. It decides how many fit on a page. It has a second value for a finger and a third for a narrow window, and so has `--button-height`. |
| `--symbol-size`, `--button-height` | Symbols and labels, and buttons and fields |
| `--height-text` | The least height of the field for a text |
| `--width-list`, `--width-article`, `--width-form`, `--width-dialog` | The greatest widths |
| `--width-pages` | The menu of the admin app. The newsreader does not use it. |
| `--popup-x`, `--popup-y` | Where the menu of a row opens. The app sets them; a theme does not. |
| `--edge-top`, `--edge-bottom`, `--edge-left`, `--edge-right` | What a phone keeps for itself at the edges of its screen |
| `--width-author`, `--width-number`, `--indent` | Columns of the menu, and how much an answer is indented |

## Classes and ids

| Name | What it is |
|---|---|
| `.app`, `.app-header`, `.app-title`, `.app-main`, `#header`, `#title`, `#main` | The frame |
| `#connection`, `.connection`, `.connection-text` | The note that the connection is gone or marks wait |
| `#caps`, `.caps` | The note that Caps Lock is on |
| `.app-footer`, `.app-place`, `#footer`, `#place`, `#go`, `.go`, `.go-text` | The bar at the bottom with the button to go on, and the note beside the title |
| `.button`, `.field`, `.key`, `.logout` | Buttons, text fields, the name of a key, and the button to log out |
| `.button.is-main`, `.button.is-framed` | The button to go on with, and one with a frame |
| `.spoken`, `.grow` | Text that only a screen reader gets, and the empty space in a bar |
| `.quiet`, `.error`, `.notice`, `.notice-text`, `.notice-title` | Text that matters less, errors, and a box with a note |
| `#motd`, `.motd`, `.motd-text` | The message of the day |
| `.start`, `.start-text` | The page while the app starts |
| `#login`, `.login`, `.login-title`, `.login-intro`, `.login-form`, `.login-label`, `.login-button`, `.login-error` | The login |
| `#message`, `.message`, `.message-box`, `.message-text`, `.message-undo` | The message at the bottom, and its button to undo |
| `.page`, `.page-actions` | What scrolls between the bars |
| `.done`, `.done-title`, `.done-text` | What shows when all is read |
| `#groups`, `#all-groups`, `.groups` | The subscribed groups, all groups, and both lists |
| `.group`, `.group-open`, `.group-text`, `.group-name`, `.group-description`, `.group-count`, `.group-mark`, `.group-actions` | A group and its parts. `.group` has `.has-news`, `.is-subscribed`, or `.is-target` while another one is dragged over it. |
| `#kept`, `.kept`, `.kept-subject`, `.kept-from`, `.kept-age`, `.kept-note` | What is kept for later, over all groups. Its rows are like those of groups. |
| `#write`, `.write`, `.write-label`, `.write-field`, `#write-text`, `.write-text`, `.write-note`, `.write-notes`, `.write-error`, `#write-name`, `#write-address`, `#write-seen`, `#write-groups`, `#write-groups-notes`, `#write-subject` | The form for an answer or a new thread. A note that the reader should not miss has `.is-warning`. |
| `#draft`, `.draft`, `.draft-text` | The line that says that a text waits |
| `.article-follow`, `.article-mail`, `.article-rule`, `.article-cancel` | Answer, mail to the author, make a rule, and take back, next to the other buttons of an article |
| `#intro`, `.intro`, `#intro-title`, `.intro-text`, `.intro-actions` | The three steps of the first visit, a `.notice` |
| `#asking`, `.asking` | The question before a very long menu |
| `#catch-up`, `.catch-up`, `#catch-up-all`, `.catch-up-all`, `.catch-up-choice` | One decision for each group, with rows like those of groups |
| `#filter`, `.filter`, `.filter-label`, `#found`, `.found`, `.first-visit` | The search for groups |
| `#menu`, `.menu`, `.menu-space`, `.menu-ruler`, `.menu-empty` | The menu of a group, the place for it, what measures the rows, and an empty menu |
| `.menu-view`, `.find`, `#find`, `.find-field`, `.find-count` | The menu with the search above it, and the parts of the search |
| `.search`, `.search-words`, `.search-limits`, `.search-part`, `.search-label`, `.search-field`, `.search-all`, `.search-all-text`, `.search-fold`, `.search-hint`, `.search-error`, `#search-error`, `#search-hint`, `#search-groups-hint`, `#search-names` | The form of the search over all groups: the line with the subject, the line with the other fields, a field with its label, the button that empties the groups, and the one that folds the fields in a narrow window |
| `#search-status`, `.search-status`, `#search-problem`, `.search-problem` | How much was found, and why nothing came |
| `#hits`, `#whole-thread`, `.hits`, `.hit`, `.hit-open`, `.hit-groups`, `.whole-title` | What was found, and the whole thread of a hit with its subject. The rows are a `.thread` with `.hit`, and an `.article-row`, with the parts and states of these. |
| `.thread` | A row of the menu. It has `.is-selected`, `.is-partly-selected`, `.is-by-rule` if only rules selected it, `.is-hidden` if a rule hides it, `.is-read`, `.is-later` and `.is-current`, and for a screen reader `aria-selected` and `aria-expanded`. |
| `.thread-state`, `.thread-label`, `.thread-mark`, `.thread-title`, `.thread-open`, `.thread-sign`, `.thread-subject`, `.thread-show`, `.thread-author`, `.thread-count`, `.thread-age`, `.thread-more`, `.symbol` | The parts of a row |
| `.article-row`, `.article-row-title`, `.article-row-author`, `.article-row-lines`, `.article-row-thread` | A row for one article of an open thread, with the states of `.thread`, and its parts. The title has `is-depth-0` to `is-depth-6` for the place in the thread. |
| `.popup-button`, `#popup`, `.popup`, `.popup-items`, `.popup-item`, `.popup-text` | The button at the end of a row, and the menu that it opens, which an article has too |
| `#article`, `.article`, `.article-header`, `#article-title`, `.article-title`, `.article-by`, `.article-author`, `.article-date`, `.article-groups` | An article and its heading. It has `.is-fixed-width` if the reader wants that typeface. |
| `.article-top`, `.article-actions`, `.article-action`, `.article-icon`, `.article-split`, `.article-more` | The heading with what can be done beside it: the buttons, the picture on each, the line between groups of them, and the button for the menu with the rest. `.article-top` and `.article-actions` have `.is-icons` if the buttons are icons. |
| `.article-answers`, `.article-thread`, `.article-older`, `.article-source`, `.article-keep` | Single buttons of these |
| `.article-charset` | The choice of a character set, in the menu |
| `.article-body`, `.article-text`, `.article-note`, `.article-link`, `.article-link-host` | Its text, notes of the app, links, and the real host of a link that hides it |
| `.article-quotes`, `.article-quote`, `.article-fold` | A quotation with its levels `.is-level-1` to `.is-level-3`, and the button that opens the older levels of a long one. `.is-continued` is the part of a quotation that follows another part |
| `.article-signature`, `.article-inner`, `.article-inner-title` | The signature, and an article inside the article |
| `.attachment`, `.attachment-line`, `.attachment-name`, `.attachment-type`, `.attachment-image` | An attachment |
| `#older`, `.older`, `.older-list`, `.older-row`, `.older-mark`, `.older-steps`, `.older-step`, `.older-fold`, `.older-box`, `.older-open`, `.older-author`, `.older-age`, `.older-count` | The thread of an article as a tree, and the parts of a row: the button to fold with its square, the button that is the rest of the line, whether it is unread, a line for each level, and how many are folded. A row has `.is-read`, or `.is-current` for the article on the screen. |
| `.dialog`, `.dialog-content`, `.dialog-header`, `.dialog-title`, `.dialog-text`, `.dialog-actions`, `#help`, `#settings`, `#go-to`, `#logout` | The dialogs: keys, settings, going to a group, and the question before a logout |
| `.commands`, `.command`, `.command-text`, `.command-keys` | The keys of a screen. A `.command` that only explains has `.is-label`. |
| `.help-handbook`, `.help-link` | The line above the keys of a screen, and its link to the handbook for readers |
| `#rule`, `.rule-form`, `.rule-legend`, `.choice`, `.choice-label`, `.choice-text`, `.rule-about`, `.rule-groups`, `.rule-days`, `.rule-error` | The dialogue for a rule. A `.choice` offers one of a few. |
| `#rules`, `.rule`, `.rule-text`, `.rule-ended` | The list of rules, with rows like those of groups. One that does nothing any more has `.is-ended`. |
| `.setting`, `.setting-label`, `.setting-box`, `.setting-help`, `.setting-name`, `.setting-text`, `.setting-error` | A setting |
| `#go-to-field`, `#go-to-list`, `.options`, `.option`, `.option-name`, `.option-count`, `.options-note` | The groups to go to. The one that Enter takes has `.is-current`. |
