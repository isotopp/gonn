// What is sent to gonn when the marks of articles change.

import type { ArticleState, MarksRequest, Range } from "./api";

/** Changed marks of one group that were not sent yet. */
export interface Batch {
  readonly group: string;
  readonly marks: ReadonlyMap<number, ArticleState>;
  /** Everything here becomes read, also numbers whose article is gone. */
  readonly finish?: { readonly from: number; readonly to: number; readonly except: ReadonlySet<number> };
}

/** The marks that differ after a step, or undefined if none does. */
export function changedMarks(
  group: string,
  before: ReadonlyMap<number, ArticleState>,
  after: ReadonlyMap<number, ArticleState>,
): Batch | undefined {
  const marks = new Map([...after].filter(([number, state]) => before.get(number) !== state));
  return marks.size > 0 ? { group, marks } : undefined;
}

/**
 * Joins two batches into one that has the effect of both, one after the
 * other. Two that each finish a group are not joined.
 */
export function joinBatches(first: Batch, then: Batch): Batch | undefined {
  if (first.group !== then.group || (first.finish && then.finish)) {
    return undefined;
  }
  const { finish } = then;
  const kept = [...first.marks].filter(([number]) => !finish || number < finish.from || number > finish.to || finish.except.has(number));
  const both = finish ?? first.finish;
  return { group: first.group, marks: new Map([...kept, ...then.marks]), ...(both ? { finish: both } : {}) };
}

export function requestOf({ group, marks, finish }: Batch): MarksRequest {
  const numbers = (state: ArticleState) =>
    [...marks].filter(([, other]) => other === state).map(([number]) => number);
  const lists = { unread: numbers("unread"), selected: numbers("selected"), later: numbers("later") };
  let read: (number | Range)[];
  if (finish) {
    const { from, to } = finish;
    const except = [...finish.except].filter((number) => marks.get(number) !== "read");
    const gaps = [...new Set([...except, ...lists.unread, ...lists.selected, ...lists.later])]
      .filter((number) => number >= from && number <= to).sort((a, b) => a - b);
    read = [];
    let next = from;
    for (const gap of [...gaps, to + 1]) {
      if (next < gap) {
        read.push(next === gap - 1 ? next : [next, gap - 1]);
      }
      next = gap + 1;
    }
    read.push(...rangesOf(numbers("read").filter((number) => number < from || number > to)));
  } else {
    read = rangesOf(numbers("read"));
  }
  return {
    group,
    ...(read.length > 0 ? { read } : {}),
    ...(lists.unread.length > 0 ? { unread: rangesOf(lists.unread) } : {}),
    ...(lists.selected.length > 0 ? { selected: rangesOf(lists.selected) } : {}),
    ...(lists.later.length > 0 ? { later: rangesOf(lists.later) } : {}),
  };
}

/** Numbers that follow each other become one range. */
export function rangesOf(numbers: readonly number[]): (number | Range)[] {
  const ranges: (number | Range)[] = [];
  for (const number of [...numbers].sort((a, b) => a - b)) {
    const last = ranges[ranges.length - 1];
    const [first, end] = typeof last === "number" ? [last, last] : last ?? [0, -1];
    if (last !== undefined && number === end + 1) {
      ranges[ranges.length - 1] = [first, number];
    } else if (last === undefined || number !== end) {
      ranges.push(number);
    }
  }
  return ranges;
}
