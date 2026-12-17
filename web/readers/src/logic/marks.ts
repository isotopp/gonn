// What is sent to gonn when the marks of articles change.

import type { ArticleState, MarksRequest, Range } from "./api";

/** Changed marks of one group that were not sent yet. */
export interface Batch {
  readonly group: string;
  readonly marks: ReadonlyMap<number, ArticleState>;
  /** Everything up to this number becomes read, but for `marks`. Only for a group without a single unread article. */
  readonly clear?: number;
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

/** Joins two batches of one group into one that has the effect of both, one after the other. */
export function joinBatches(first: Batch, then: Batch): Batch {
  const kept = [...first.marks].filter(([number]) => number > (then.clear ?? 0));
  const clear = Math.max(first.clear ?? 0, then.clear ?? 0);
  return { group: first.group, marks: new Map([...kept, ...then.marks]), ...(clear > 0 ? { clear } : {}) };
}

export function requestOf({ group, marks, clear = 0 }: Batch): MarksRequest {
  const numbers = (state: ArticleState) => [...marks].filter(([, other]) => other === state).map(([number]) => number);
  const kept = [...marks].filter(([number, state]) => number <= clear && state !== "read").map(([number]) => number).sort((a, b) => a - b);
  const cleared = [...kept, clear + 1].flatMap((end, at): (number | Range)[] => {
    const start = (kept[at - 1] ?? 0) + 1;
    return start < end - 1 ? [[start, end - 1]] : start < end ? [start] : [];
  });
  const lists = [
    ["read", [...cleared, ...rangesOf(numbers("read").filter((number) => number > clear))]],
    ...(["unread", "selected", "later"] as const).map((state) => [state, rangesOf(numbers(state))] as const),
  ] as const;
  return { group, ...Object.fromEntries(lists.filter(([, ranges]) => ranges.length > 0)) };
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
