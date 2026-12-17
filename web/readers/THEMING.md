# Themes for the newsreader

A theme is a style sheet that comes after the app's own. There is no switch for themes yet; this page says what a theme may rely on.

- It sets the custom properties of [`src/styles/theme.css`](src/styles/theme.css) again. That is enough for other colours, fonts, sizes and distances.
- It selects by the classes and ids below for anything else. The app's own rules select by one or two classes, so a rule of the theme with the same classes wins.
- It must not rely on the names of elements, their order or their nesting.

Light and dark are two sets of values for the same names. The app follows the system. A theme for both sets its colours twice, the second time in `@media (prefers-color-scheme: dark)`.

A name on this page stays. A test fails when one is gone from the app, and when the app has a custom property that is not here.

## Custom properties

| Name | For |
|---|---|
| `--color-page`, `--color-panel` | The background of the page, and of bars, dialogs and fields |
| `--color-text`, `--color-text-quiet` | Text, and text that matters less |
| `--color-line`, `--color-field-line` | Lines that separate, and the frames of fields and buttons |
| `--color-hover`, `--color-selected` | The background under the mouse, and of selected rows |
| `--color-accent`, `--color-on-accent` | The main button, marks and the focus, and text on them |
| `--color-error` | Text of errors |
| `--color-message`, `--color-on-message` | The message at the bottom, and its text |
| `--color-backdrop` | What dims the page behind a dialog |
| `--font-text`, `--font-article`, `--font-code` | The app, the text of articles, and keys, labels and source |
| `--text-tiny`, `--text-small`, `--text-normal`, `--text-title`, `--text-heading`, `--text-symbol` | Sizes of text |
| `--line-normal`, `--line-tight`, `--line-article` | Heights of lines |
| `--weight-strong` | The weight of strong text |
| `--space-1` to `--space-6` | Distances, from small to large |
| `--radius-small`, `--radius`, `--radius-large` | Round corners |
| `--border`, `--border-strong`, `--focus` | The width of lines, of the mark of a quotation, and of the focus |
| `--row-height` | The height of a row in the menu. It decides how many fit on a page. |
| `--symbol-size`, `--button-height` | Symbols and labels, and buttons and fields |
| `--width-list`, `--width-article`, `--width-form`, `--width-dialog` | The greatest widths |
| `--width-author`, `--width-number` | Columns of the menu |

## Classes and ids

| Name | What it is |
|---|---|
| `.app`, `.app-header`, `.app-title`, `.app-main`, `#header`, `#title`, `#main` | The frame |
| `.button`, `.field` | Buttons and text fields |
| `.button.is-main`, `.button.is-framed` | The button to go on with, and one with a frame |
| `.quiet`, `.error`, `.notice`, `.notice-text`, `.notice-title` | Text that matters less, errors, and a box with a note |
| `#motd`, `.motd`, `.motd-text` | The message of the day |
| `.start`, `.start-text` | The page while the app starts |
| `#login`, `.login`, `.login-title`, `.login-intro`, `.login-form`, `.login-label`, `.login-button`, `.login-error` | The login |
| `#groups`, `.groups`, `.group` | The list of groups |
