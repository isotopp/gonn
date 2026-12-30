// Words that several pages use.

/** 1,204,332: the same on all pages, whatever the language of the browser is. */
export const numberText = (count: number) => count.toLocaleString("en");

/** A number and its noun, such as "1 group" or "2,000 groups". */
export const plural = (count: number, one: string, many = `${one}s`) => `${numberText(count)} ${count === 1 ? one : many}`;

/** Who sent an article: a peer, or a reader, whose account a read-only account does not learn. */
export const sourceText = ({ peer, account }: { readonly peer: string; readonly account?: string }): string => (peer !== "" ? peer : account ? `${account}, a reader` : "a reader");

/** What a form says that was not sent, since nothing in it is new. */
export const unchanged = "gonn has this already.";
/** What it says if the problem is at one of its fields. */
export const seeAbove = "Nothing was saved: see above.";
