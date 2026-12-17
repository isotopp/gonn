import { expect, it } from "vitest";
import type { ArticleState } from "./api";
import { changedMarks, joinBatches, rangesOf, requestOf, type Batch } from "./marks";

const marks = (states: Record<number, ArticleState>) => new Map(Object.entries(states).map(([number, state]) => [Number(number), state]));
const batch = (states: Record<number, ArticleState>, finish?: [number, number, ...number[]]): Batch => ({
  group: "g", marks: marks(states), ...(finish ? { finish: { from: finish[0], to: finish[1], except: new Set(finish.slice(2)) } } : {}),
});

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

it("a finished group is read up to its end, but for what is kept", () => {
  expect(requestOf(batch({}, [1, 10]))).toEqual({ group: "g", read: [[1, 10]] });
  expect(requestOf(batch({ 4: "read" }, [1, 10, 1, 4, 6, 10]))).toEqual({ group: "g", read: [[2, 5], [7, 9]] });
  expect(requestOf(batch({ 4: "selected", 12: "read" }, [2, 10]))).toEqual({ group: "g", read: [[2, 3], [5, 10], 12], selected: [4] });
});

it("joined batches have the effect of both", () => {
  expect(requestOf(joinBatches(batch({ 1: "selected", 2: "selected" }), batch({ 2: "unread", 3: "read" }))!))
    .toEqual({ group: "g", read: [3], unread: [2], selected: [1] });
  // Selected, and then finished with the group but for 5.
  expect(requestOf(joinBatches(batch({ 1: "selected", 5: "selected", 20: "selected" }), batch({}, [1, 9, 5]))!))
    .toEqual({ group: "g", read: [[1, 4], [6, 9]], selected: [5, 20] });
  // Finished, and then taken back in part.
  expect(requestOf(joinBatches(batch({}, [1, 9, 5]), batch({ 2: "unread", 3: "selected" }))!))
    .toEqual({ group: "g", read: [1, 4, [6, 9]], unread: [2], selected: [3] });
  expect(joinBatches(batch({}, [1, 9]), batch({}, [5, 12]))).toBeUndefined();
  expect(joinBatches(batch({ 1: "read" }), { ...batch({ 1: "read" }), group: "other" })).toBeUndefined();
});
