/** Whether a row has all words of the filter somewhere in its texts, in any case. */
export function matches(filter: string, texts: readonly string[]): boolean {
  const text = texts.join("\n").toLowerCase();
  return filter.toLowerCase().split(/\s+/).every((word) => text.includes(word));
}
