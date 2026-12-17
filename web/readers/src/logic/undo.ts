// Taking back the last actions.

import type { ArticleState, Group } from "./api";
import type { Edit } from "./groups";
import type { Later } from "./later";
import type { Place } from "./place";
import type { RuleChange } from "./rules";
import type { Visit } from "./visit";
import type { Writing } from "./write";

/** Marks that an action changed outside of the open group. */
export interface Change {
  readonly group: string;
  readonly before: ReadonlyMap<number, ArticleState>;
  readonly after: ReadonlyMap<number, ArticleState>;
}

export interface Action {
  /** The visit before the action and after it, unless it was outside of a group. */
  readonly before?: Visit | undefined;
  readonly after?: Visit | undefined;
  readonly changes?: readonly Change[];
  readonly rule?: RuleChange;
  /** A text that was discarded. */
  readonly writing?: Writing;
  /** Where undo leads, if not to the group of the visit. */
  readonly place?: Place;
  /** The list of what is kept for later, before the action. */
  readonly later?: Later;
  /** Subscribes again, at the same place. */
  readonly edit?: Edit;
  readonly group?: Group;
}

export const undoable = 10;

/**
 * The visit without the action, and the marks that gonn has until then.
 * `last` is how the group was left, or is now: what it has besides the action
 * stays, also if its menu is a newer one. That one lacks what was read.
 */
export function takeBack(last: Visit, before: Visit, after: Visit): { visit: Visit; known: ReadonlyMap<number, ArticleState> } {
  const same = last.menu === before.menu;
  const known = new Map(same ? last.marks : []);
  const marks = new Map(known);
  const chosen = new Set<number>();
  const kept = new Set<number>();
  for (const [number, state] of before.marks) {
    known.set(number, last.marks.get(number) ?? "read");
    const undone = after.marks.get(number) !== state || after.chosen.has(number) !== before.chosen.has(number) || after.kept.has(number) !== before.kept.has(number);
    const from = undone ? before : last;
    marks.set(number, undone ? state : known.get(number)!);
    if (from.chosen.has(number)) {
      chosen.add(number);
    }
    if (from.kept.has(number)) {
      kept.add(number);
    }
  }
  return { visit: { ...before, marks, chosen, kept, fit: last.fit, rules: same ? last.rules : { ...last.rules, stay: before.rules.stay } }, known };
}

/** The visit after marks that were made outside of it. */
export function withMarks(visit: Visit, changed: Change["after"]): Visit {
  const there = [...changed].filter(([number]) => visit.marks.has(number));
  const set = (old: ReadonlySet<number>, state: ArticleState) => new Set([...[...old].filter((number) => !changed.has(number)), ...there.filter(([, other]) => other === state).map(([number]) => number)]);
  return { ...visit, marks: new Map([...visit.marks, ...there]), chosen: set(visit.chosen, "selected"), kept: set(visit.kept, "later") };
}
