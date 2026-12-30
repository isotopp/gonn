// The junk list, as GET /junk-list has it (internal/junklist).

export interface JunkList {
  readonly patterns: readonly string[];
  /** The list as exclusions, for the end of a subscription at a peer. */
  readonly subscription: string;
}

/** The patterns in a text, with commas between them. */
export const splitPatterns = (text: string) => text.split(",").map((each) => each.trim()).filter(Boolean);

/**
 * Which of the names the junk list has, as gonn decides it: the pattern with the most
 * components counts, and a name alone before each hierarchy.
 */
export function junked(patterns: readonly string[], names: readonly string[]): string[] {
  const found = new Map(patterns.map((pattern) => (pattern.startsWith("!") ? [pattern.slice(1), false] : [pattern, true])));
  return names.filter((name) => {
    let junk = found.get("*") ?? false;
    for (let dot = name.indexOf("."); dot >= 0; dot = name.indexOf(".", dot + 1)) {
      junk = found.get(`${name.slice(0, dot)}.*`) ?? junk;
    }
    return found.get(name) ?? junk;
  });
}
