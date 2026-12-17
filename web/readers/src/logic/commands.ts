// What each screen can do, with its keys. The keyboard, the help page and
// its buttons all come from this table.

export type ScreenName = "groups" | "all";

export type CommandId =
  | "go" | "up" | "down" | "moveUp" | "moveDown" | "unsubscribe" | "findGroups" | "myGroups";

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
};

export function commandOf(screen: ScreenName, key: string): CommandId | undefined {
  return commands[screen].find((command) => command.keys.includes(key))?.id;
}
