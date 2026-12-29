// What the reader searches for, as he typed it, and how gonn is asked for it.

export interface Query {
  /** Words that must be in the subject. Quotes make a phrase. */
  readonly subject: string;
  /** Words that must be in the name or address of the author. */
  readonly author: string;
  /** Names or patterns, such as `comp.lang.*,!comp.lang.c`. Empty for all groups. */
  readonly groups: string;
  /** The first and the last day, such as `2026-12-16`, or empty. */
  readonly first: string;
  readonly last: string;
}

/** The options of gonn's search. One that is not needed is missing. */
export type SearchOptions = Partial<Record<keyof Query | "page", string>>;

export const noQuery: Query = { subject: "", author: "", groups: "", first: "", last: "" };

export const queryFields = Object.keys(noQuery) as readonly (keyof Query)[];

/** gonn searches for words only. Quotes alone are none. */
export const hasWords = ({ subject, author }: Query) => /[^\s"“”„]/.test(subject + author);

export const sameQuery = (a: Query, b: Query) => queryFields.every((field) => a[field] === b[field]);

/** Reads a query from the address, which anybody can have written. */
export function queryOf(given: URLSearchParams): Query {
  const day = (name: string) => /^\d{4}-\d\d-\d\d$/.exec(given.get(name) ?? "")?.[0] ?? "";
  const text = (name: string) => given.get(name) ?? "";
  return { subject: text("subject"), author: text("author"), groups: text("groups"), first: day("first"), last: day("last") };
}

/** Minutes that the clock of the reader is ahead of UTC at a time. */
export type OffsetAt = (time: Date) => number;

const here: OffsetAt = (time) => -time.getTimezoneOffset();

/**
 * The options for gonn. Its days are those of UTC unless they name a zone. The
 * zone of the reader has another offset in summer, so each day gets its own:
 * the first one that of its beginning, and the last one that of its end.
 */
export function optionsOf({ subject, author, groups, first, last }: Query, offsetAt = here): SearchOptions {
  const options: SearchOptions = {
    subject: subject.trim(),
    author: author.trim(),
    groups: groups.split(/[\s,]+/).filter((name) => name !== "").join(","),
    first: first && first + zone(offsetAt(localTime(first, 0, 0))),
    last: last && last + zone(offsetAt(localTime(last, 1, -1))),
  };
  return Object.fromEntries(Object.entries(options).filter(([, value]) => value !== ""));
}

/** The beginning of a day where the reader is, with so many days and milliseconds added. */
function localTime(day: string, days: number, milliseconds: number): Date {
  const [year, month, date] = day.split("-").map(Number) as [number, number, number];
  return new Date(year, month - 1, date + days, 0, 0, 0, milliseconds);
}

function zone(offset: number): string {
  const minutes = Math.abs(offset);
  const two = (n: number) => `${Math.floor(n)}`.padStart(2, "0");
  return `${offset < 0 ? "-" : "+"}${two(minutes / 60)}:${two(minutes % 60)}`;
}
