// What each screen can do, with its keys. The keyboard, the help page and
// its buttons all come from this table.

export type ScreenName = "groups" | "all" | "menu" | "article";

export type CommandId =
  | "go" | "up" | "down" | "moveUp" | "moveDown" | "unsubscribe" | "findGroups" | "myGroups"
  | "toggle" | "open" | "close" | "openLabel" | "previousPage" | "nextPageUnseen" | "back";

export interface Command {
  readonly id: CommandId;
  readonly keys: readonly string[];
  readonly label: string;
}

export const commands: Readonly<Record<ScreenName, readonly Command[]>> = {
  groups: [
    { id: "go", keys: ["Space"], label: "Read the first group with news" },
    { id: "up", keys: ["ArrowUp"], label: "Previous group" },
    { id: "down", keys: ["ArrowDown"], label: "Next group" },
    { id: "moveUp", keys: ["Shift+ArrowUp"], label: "Move the group up" },
    { id: "moveDown", keys: ["Shift+ArrowDown"], label: "Move the group down" },
    { id: "unsubscribe", keys: ["U"], label: "Unsubscribe from the group" },
    { id: "findGroups", keys: ["A"], label: "Find and choose groups" },
  ],
  all: [
    { id: "up", keys: ["ArrowUp"], label: "Previous group" },
    { id: "down", keys: ["ArrowDown"], label: "Next group" },
    { id: "myGroups", keys: ["Escape"], label: "Show my groups" },
  ],
  menu: [
    { id: "go", keys: ["Space"], label: "Go on: the next page, then the selected articles, then the next group" },
    { id: "toggle", keys: ["."], label: "Select the row of the cursor, or release it" },
    { id: "up", keys: ["ArrowUp"], label: "Previous row" },
    { id: "down", keys: ["ArrowDown"], label: "Next row" },
    { id: "open", keys: ["ArrowRight"], label: "Open the thread, or show the article" },
    { id: "close", keys: ["ArrowLeft", ")"], label: "Close the thread" },
    { id: "openLabel", keys: ["("], label: "Open the thread whose label follows" },
    { id: "previousPage", keys: ["Shift+Space", "PageUp", "<"], label: "Previous page" },
    { id: "nextPageUnseen", keys: ["PageDown"], label: "Next page, passing nothing over" },
  ],
  article: [
    { id: "go", keys: ["Space"], label: "Go on" },
    { id: "back", keys: ["=", "Escape"], label: "Back to the menu" },
  ],
};

export function commandOf(screen: ScreenName, key: string): CommandId | undefined {
  return commands[screen].find((command) => command.keys.includes(key))?.id;
}
