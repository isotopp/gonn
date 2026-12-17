// The list of subscribed groups: changes to it, and finding groups.

/**
 * A change names groups and not positions, so that it can be applied to the
 * list of another device too.
 */
export type Edit =
  | { readonly kind: "add"; readonly name: string; /** null for the start, missing for the end. */ readonly after?: string | null }
  | { readonly kind: "remove"; readonly name: string }
  | { readonly kind: "move"; readonly name: string; /** null for the end. */ readonly before: string | null };

/** Applies an edit. What it wants may be there already, or have lost its neighbour. */
export function applyEdit(names: readonly string[], edit: Edit): readonly string[] {
  switch (edit.kind) {
    case "add": {
      if (names.includes(edit.name)) {
        return names;
      }
      const at = edit.after === null ? 0 : edit.after === undefined ? names.length : names.indexOf(edit.after) + 1 || names.length;
      return [...names.slice(0, at), edit.name, ...names.slice(at)];
    }
    case "remove":
      return names.includes(edit.name) ? names.filter((name) => name !== edit.name) : names;
    case "move": {
      if (!names.includes(edit.name) || edit.before === edit.name) {
        return names;
      }
      const others = names.filter((name) => name !== edit.name);
      const at = edit.before === null ? others.length : others.indexOf(edit.before);
      return at < 0 ? names : [...others.slice(0, at), edit.name, ...others.slice(at)];
    }
  }
}

/** The edit that takes back a removal. */
export function restoring(names: readonly string[], name: string): Edit {
  const at = names.indexOf(name);
  return { kind: "add", name, after: at > 0 ? names[at - 1]! : null };
}

/** Moves a group up or down by one place, if there is one. */
export function moveBy(names: readonly string[], name: string, by: -1 | 1): Edit | undefined {
  const at = names.indexOf(name);
  const to = at + by;
  if (at < 0 || to < 0 || to >= names.length) {
    return undefined;
  }
  return { kind: "move", name, before: (by < 0 ? names[to] : names[to + 1]) ?? null };
}

/** Letters with a stroke, which Unicode does not take apart. */
const strokes: Readonly<Record<string, string>> = { ø: "o", ł: "l", đ: "d", ħ: "h", æ: "ae", œ: "oe" };

/** Text to compare, without accents and case. In upper case, ß is SS. */
export const plain = (text: string) =>
  text.normalize("NFKD").replace(/\p{Mn}/gu, "").replace(/ẞ/g, "ß").toUpperCase().toLowerCase().replace(/[øłđħæœ]/g, (letter) => strokes[letter]!);

export const wordsOf = (query: string) => plain(query).split(/\s+/).filter((word) => word !== "");

/** The groups with all words of the query in the name or the description. */
export function findGroups<G extends { readonly name: string; readonly description: string }>(
  groups: readonly G[],
  query: string,
): readonly G[] {
  const words = wordsOf(query);
  if (words.length === 0) {
    return groups;
  }
  return groups.filter((group) => {
    const text = plain(`${group.name} ${group.description}`);
    return words.every((word) => text.includes(word));
  });
}
