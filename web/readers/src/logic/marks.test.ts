import { expect, it } from "vitest";
import type { ArticleState } from "./api";
import { changedMarks, joinBatches, rangesOf, requestOf, type Batch } from "./marks";

const marks = (states: Record<number, ArticleState>) => new Map(Object.entries(states).map(([number, state]) => [Number(number), state]));
const batch = (states: Record<number, ArticleState>, clear?: number): Batch => ({ group: "g", marks: marks(states), ...(clear ? { clear } : {}) });

it("numbers in a row become a range", () => {
  expect(rangesOf([5, 1, 2, 3, 9, 10, 3])).toEqual([[1, 3], 5, [9, 10]]);
  expect(rangesOf([])).toEqual([]);
});

it("only what changed is sent", () => {
  const before = marks({ 1: "unread", 2: "selected", 3: "later" });
  expect(changedMarks("g", before, before)).toBeUndefined();
  const changed = changedMarks("g", before, marks({ 1: "read", 2: "selected", 3: "selected" }))!;
  expect(requestOf(changed)).toEqual({ group: "g", read: [1], selected: [3] });
});

it("a cleared group is read up to its end, but for what has a mark", () => {
  expect(requestOf(batch({}, 1))).toEqual({ group: "g", read: [1] });
  expect(requestOf(batch({}, 10))).toEqual({ group: "g", read: [[1, 10]] });
  expect(requestOf(batch({ 1: "unread", 4: "read", 6: "later", 8: "unread", 10: "selected", 12: "read" }, 10)))
    .toEqual({ group: "g", read: [[2, 5], 7, 9, 12], unread: [1, 8], selected: [10], later: [6] });
});

it("joined batches have the effect of both", () => {
  expect(requestOf(joinBatches(batch({ 1: "selected", 2: "selected" }), batch({ 2: "unread", 3: "read" }))))
    .toEqual({ group: "g", read: [3], unread: [2], selected: [1] });
  // Marked, and then cleared.
  expect(requestOf(joinBatches(batch({ 1: "selected", 20: "selected" }), batch({}, 9)))).toEqual({ group: "g", read: [[1, 9]], selected: [20] });
  // Cleared, and then taken back in part.
  expect(requestOf(joinBatches(batch({}, 9), batch({ 2: "unread", 3: "selected" })))).toEqual({ group: "g", read: [1, [4, 9]], unread: [2], selected: [3] });
  expect(requestOf(joinBatches(batch({}, 9), batch({}, 12)))).toEqual({ group: "g", read: [[1, 12]] });
});
