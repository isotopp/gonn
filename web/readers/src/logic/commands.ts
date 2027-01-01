// What each screen can do, with its keys. The keyboard, the help page and
// its buttons all come from this table.

import { isSingle } from "./keys";

export type ScreenName = "groups" | "all" | "later" | "rules" | "catchUp" | "menu" | "article" | "search" | "thread" | "write";

export type CommandId =
  | "go" | "up" | "down" | "moveUp" | "moveDown" | "unsubscribe" | "findGroups" | "myGroups"
  | "toggle" | "open" | "close" | "openLabel" | "previousPage" | "nextPageUnseen" | "back"
  | "goUnseen" | "finishAll" | "readNow" | "nextGroup" | "previousGroup" | "goTo" | "help" | "settings" | "undo"
  | "rowMenu" | "logout" | "later" | "laterList" | "rule" | "rules" | "hiddenThreads" | "find" | "chooseFound" | "endFind" | "catchUp" | "followUp" | "mailAuthor" | "newThread" | "cancelArticle" | "closeWriting" | "discard" | "intro"
  | "previousScreen" | "nextScreen" | "next" | "previous" | "skipThread" | "addThread" | "quotes" | "older" | "answered" | "source"
  | "search" | "thread" | "moreHits";

export interface Command {
  readonly id: CommandId;
  readonly keys: readonly string[];
  readonly label: string;
}

/** These keys do the same on every screen, so no screen may use one of them for something else. */
const anywhere: readonly Command[] = [
  { id: "undo", keys: ["Undo"], label: "Take back the last action, up to ten times" },
  { id: "goTo", keys: ["G"], label: "Go to a group by its name" },
  { id: "findGroups", keys: ["S"], label: "Find groups, to subscribe" },
  { id: "search", keys: ["/"], label: "Search all groups by subject and author" },
  { id: "help", keys: ["?"], label: "Show the keys of this screen" },
  { id: "rules", keys: ["E"], label: "Show my rules, to change them or make one" },
  { id: "intro", keys: [], label: "Show the three steps of the first visit again" },
  { id: "settings", keys: [], label: "Settings" },
  { id: "logout", keys: [], label: "Log out" },
];

/** Where L is another key. */
const laterList: Command = { id: "laterList", keys: [], label: "Show what I kept for later, in all groups" };

const betweenGroups: readonly Command[] = [
  { id: "nextGroup", keys: ["N"], label: "Next group. What you passed over is marked read" },
  { id: "previousGroup", keys: ["P"], label: "Previous group. What you passed over is marked read" },
];

export const commands: Readonly<Record<ScreenName, readonly Command[]>> = {
  groups: [
    { id: "go", keys: ["Space"], label: "Read the first group with news" },
    { id: "up", keys: ["ArrowUp"], label: "Previous group" },
    { id: "down", keys: ["ArrowDown"], label: "Next group" },
    { id: "moveUp", keys: ["Shift+ArrowUp"], label: "Move the group up" },
    { id: "moveDown", keys: ["Shift+ArrowDown"], label: "Move the group down" },
    { id: "unsubscribe", keys: ["U"], label: "Unsubscribe from the group" },
    { id: "rowMenu", keys: [","], label: "Open the menu of the group" },
    { ...laterList, keys: ["L"] },
    { id: "catchUp", keys: ["C"], label: "After a long time: one decision for each group" },
    ...anywhere,
  ],
  all: [
    { id: "up", keys: ["ArrowUp"], label: "Previous group" },
    { id: "down", keys: ["ArrowDown"], label: "Next group" },
    { id: "back", keys: ["Escape"], label: "Back to where you were" },
    laterList,
    ...anywhere,
  ],
  later: [
    { id: "go", keys: ["Space"], label: "Read from the row of the cursor on. What you go on from is not kept any more" },
    { id: "up", keys: ["ArrowUp"], label: "Previous article" },
    { id: "down", keys: ["ArrowDown"], label: "Next article" },
    { id: "open", keys: ["ArrowRight"], label: "Show the article" },
    { id: "later", keys: ["l"], label: "Keep the article no longer" },
    { id: "rule", keys: ["K"], label: "Hide or select the thread of the article by a rule, or its subject or author" },
    { id: "rowMenu", keys: [","], label: "Open the menu of the row" },
    { id: "myGroups", keys: ["=", "Escape"], label: "Show my groups" },
    ...anywhere,
  ],
  catchUp: [
    { id: "go", keys: ["Space"], label: "Do what is chosen, or show my groups" },
    { id: "myGroups", keys: ["=", "Escape"], label: "Show my groups, and do nothing" },
    laterList,
    ...anywhere,
  ],
  rules: [
    { id: "up", keys: ["ArrowUp"], label: "Previous rule" },
    { id: "down", keys: ["ArrowDown"], label: "Next rule" },
    { id: "rule", keys: ["K"], label: "Make a rule for an author or a subject" },
    { id: "back", keys: ["=", "Escape"], label: "Back to where you were" },
    laterList,
    ...anywhere,
  ],
  search: [
    { id: "go", keys: ["Space"], label: "Read the article of the cursor, or search on if nothing was found yet" },
    { id: "up", keys: ["ArrowUp"], label: "Previous article" },
    { id: "down", keys: ["ArrowDown"], label: "Next article" },
    { id: "open", keys: ["ArrowRight"], label: "Show the article" },
    { id: "thread", keys: ["t"], label: "Show the whole thread, also what I have read" },
    { id: "moreHits", keys: ["m"], label: "Show more of what was found" },
    { id: "later", keys: ["l"], label: "Keep the article for later, or no longer" },
    { id: "rule", keys: ["K"], label: "Hide or select the thread of the article by a rule, or its subject or author" },
    { id: "rowMenu", keys: [","], label: "Open the menu of the row: thread, group, read, unread and more" },
    { id: "myGroups", keys: ["=", "Escape"], label: "Show my groups" },
    laterList,
    ...anywhere,
  ],
  thread: [
    { id: "go", keys: ["Space"], label: "Read the article of the cursor" },
    { id: "up", keys: ["ArrowUp"], label: "Previous article" },
    { id: "down", keys: ["ArrowDown"], label: "Next article" },
    { id: "open", keys: ["ArrowRight"], label: "Show the article" },
    { id: "later", keys: ["l"], label: "Keep the article for later, or no longer" },
    { id: "rule", keys: ["K"], label: "Hide or select the thread of the article by a rule, or its subject or author" },
    { id: "rowMenu", keys: [","], label: "Open the menu of the row: group, read, unread and more" },
    { id: "back", keys: ["=", "Escape"], label: "Back to what the search found" },
    laterList,
    ...anywhere,
  ],
  menu: [
    { id: "go", keys: ["Space"], label: "Go on: the next page, then the selected articles, then the next group" },
    { id: "goUnseen", keys: ["Enter"], label: "Go on, but pass nothing over: what is not selected stays unread" },
    { id: "toggle", keys: ["."], label: "Select the row of the cursor, or release it" },
    { id: "up", keys: ["ArrowUp"], label: "Previous row" },
    { id: "down", keys: ["ArrowDown"], label: "Next row" },
    { id: "open", keys: ["ArrowRight"], label: "Open the thread, or show the article" },
    { id: "close", keys: ["ArrowLeft", ")"], label: "Close the thread" },
    { id: "openLabel", keys: ["("], label: "Open the thread whose label follows" },
    { id: "later", keys: ["L"], label: "Keep for later: the label of a thread follows, or L for the row of the cursor" },
    { id: "rule", keys: ["K"], label: "Hide or select the thread of the cursor by a rule, or its subject or author" },
    { id: "newThread", keys: ["W"], label: "Write a new thread in this group" },
    { id: "find", keys: ["T"], label: "Find unread threads of this group by subject and author" },
    { id: "chooseFound", keys: ["*"], label: "Select all that the search found, or release it" },
    { id: "endFind", keys: ["Escape"], label: "End the search" },
    { id: "hiddenThreads", keys: ["H"], label: "Show the threads that rules hide, or leave them out again" },
    { id: "rowMenu", keys: [","], label: "Open the menu of the row: read, unread and more" },
    { id: "previousPage", keys: ["Shift+Space", "PageUp", "<"], label: "Previous page" },
    { id: "nextPageUnseen", keys: ["PageDown"], label: "Next page, passing nothing over" },
    { id: "finishAll", keys: ["X"], label: "Pass over all pages, then read what is selected" },
    { id: "readNow", keys: ["Z"], label: "Read what is selected now, then come back" },
    ...betweenGroups,
    { id: "unsubscribe", keys: ["U"], label: "Unsubscribe from this group" },
    laterList,
    ...anywhere,
  ],
  article: [
    { id: "go", keys: ["Space"], label: "Go on: the next screen of text, then the next article, then the next group" },
    { id: "previousScreen", keys: ["Shift+Space", "PageUp"], label: "Previous screen of text" },
    { id: "nextScreen", keys: ["PageDown"], label: "Next screen of text" },
    { id: "down", keys: ["ArrowDown", "Enter"], label: "Scroll down" },
    { id: "up", keys: ["ArrowUp"], label: "Scroll up" },
    { id: "next", keys: ["n"], label: "Next article" },
    { id: "previous", keys: ["p"], label: "Previous article" },
    { id: "skipThread", keys: ["k"], label: "Skip the rest of this thread" },
    { id: "addThread", keys: ["*"], label: "Read the rest of this thread too" },
    { id: "later", keys: ["l"], label: "Keep the article for later, and go on" },
    { id: "rule", keys: ["K"], label: "Hide or select the thread by a rule, or its subject or author" },
    { id: "followUp", keys: ["F"], label: "Answer in the group" },
    { id: "mailAuthor", keys: ["R"], label: "Answer the author by mail, in your mail program" },
    { id: "newThread", keys: ["W"], label: "Write a new thread in this group" },
    { id: "cancelArticle", keys: [], label: "Take back this article, if it is mine" },
    { id: "quotes", keys: ["q"], label: "Open or fold the quotations" },
    { id: "answered", keys: ["a"], label: "Show the article that this one answers" },
    { id: "older", keys: ["o"], label: "List the older articles of this thread" },
    { id: "thread", keys: ["t"], label: "Show the whole thread of an article that a search found" },
    { id: "source", keys: ["v"], label: "Show the source in a new tab" },
    { id: "back", keys: ["=", "Escape"], label: "Back to the menu" },
    ...betweenGroups,
    laterList,
    ...anywhere,
  ],
  // Only buttons: a key belongs to the text.
  write: [
    { id: "go", keys: [], label: "Post it. Ctrl or Cmd and Enter does that too" },
    { id: "closeWriting", keys: [], label: "Go back. The text waits here" },
    { id: "discard", keys: [], label: "Discard the text" },
    ...anywhere.filter(({ id }) => ["help", "settings", "logout"].includes(id)).map((command) => ({ ...command, keys: [] })),
  ],
};

/**
 * The commands of a screen with the keys that work. Without `single` keys
 * (letters, digits and signs, WCAG 2.1.4) there are no labels, so Enter
 * selects the row of the cursor. A narrow window does not show them either.
 */
export function commandsOf(screen: ScreenName, single: boolean, narrow = false): readonly Command[] {
  if (single && !narrow) {
    return commands[screen];
  }
  const unlabelled = commands[screen].filter(({ id }) => id !== "openLabel")
    .map((command) => (screen === "menu" && command.id === "later" ? { ...command, label: "Keep the thread of the cursor for later" } : command));
  return single ? unlabelled : unlabelled.map((command) => {
    const keys = { toggle: ["Enter"], goUnseen: [] }[command.id as string] ?? command.keys.filter((key) => !isSingle(key));
    return { ...command, keys };
  });
}

export function commandOf(screen: ScreenName, key: string, single: boolean, narrow = false): CommandId | undefined {
  return commandsOf(screen, single, narrow).find((command) => command.keys.includes(key))?.id;
}

/** The keys as `aria-keyshortcuts` spells them. */
export function shortcutsOf(keys: readonly string[]): string {
  return keys.map((key) => (key === "Undo" ? "Control+Z Meta+Z" : /^[A-Z]$/.test(key) ? `Shift+${key}` : key)).join(" ");
}

/** The key as it is shown: `X` is printed on the keyboard with Shift. */
export function keyText(key: string): string {
  const text = key.replace("ArrowUp", "↑").replace("ArrowDown", "↓").replace("ArrowLeft", "←").replace("ArrowRight", "→")
    .replace("Undo", "Ctrl/Cmd+Z").replace("Escape", "Esc").replace("PageUp", "Page ↑").replace("PageDown", "Page ↓");
  return /^[A-Z]$/.test(text) ? `Shift+${text}` : text;
}
