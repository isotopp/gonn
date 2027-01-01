import type { CommandId } from "../logic/commands";

const shapes: Partial<Record<CommandId, string>> = {
  followUp: "M9 14 4 9l5-5M4 9h10a6 6 0 0 1 0 12h-3",
  mailAuthor: "M3 6h18v12H3zM3 7l9 6 9-6",
  answered: "M18 19h-6a3 3 0 0 1-3-3V5M13 9 9 5 5 9",
  tree: "M4 3v15h7M4 9h7M14 6h6v6h-6zM14 15h6v6h-6z",
  thread: "M4 5h16M9 12h11M9 19h11M5 9v10",
  later: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18M12 7v5l3 2",
  rule: "M4 5h16l-6 7v6l-4 2v-8z",
  source: "M8 7l-5 5 5 5M16 7l5 5-5 5",
  cancelArticle: "M4 7h16M10 4h4M7 7l1 13h8l1-13",
};

/** The picture of a command, which its button names. */
export function Icon({ id }: { id: CommandId }) {
  return <svg class="article-icon" viewBox="0 0 24 24" aria-hidden="true"><path d={shapes[id]} /></svg>;
}
