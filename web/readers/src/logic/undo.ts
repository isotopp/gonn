// Taking back the last actions.

import type { ArticleState, Group } from "./api";
import type { Edit } from "./groups";
import type { Visit } from "./visit";

export interface Action {
  /** The visit before the action and after it, unless it was outside of a group. */
  readonly before?: Visit;
  readonly after?: Visit;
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
    return { visit: before, known: after.marks };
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
  return { visit: { ...before, marks, chosen, fit: current.fit }, known: current.marks };
}
