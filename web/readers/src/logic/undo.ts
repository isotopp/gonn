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
 * The visit without the action, and the marks that gonn has until then. If
 * the group is still open, what was chosen after the action stays.
 */
export function takeBack(current: Visit | undefined, before: Visit, after: Visit): { visit: Visit; known: ReadonlyMap<number, ArticleState> } {
  if (current?.menu !== before.menu) {
    const known = current?.menu.group === before.menu.group ? new Map([...after.marks, ...current.marks]) : after.marks;
    return { visit: before, known };
  }
  const marks = new Map(current.marks);
  const chosen = new Set(current.chosen);
  for (const [number, state] of before.marks) {
    const was = before.chosen.has(number);
    if (after.marks.get(number) !== state || after.chosen.has(number) !== was) {
      marks.set(number, state);
      if (was) {
        chosen.add(number);
      } else {
        chosen.delete(number);
      }
    }
  }
  return { visit: { ...before, marks, chosen, fit: current.fit, rules: current.rules }, known: current.marks };
}
