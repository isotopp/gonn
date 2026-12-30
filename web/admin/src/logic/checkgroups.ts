// What a pending checkgroups would change, and which of that somebody chose. A message can
// list tens of thousands of groups. Strangers wrote the names and descriptions, so they go
// through `visible` and are shown as text.

import { visible, type ControlMessage, type Group } from "./control";

/** The parts of a comparison, in the order of the page. */
export const partNames = ["add", "remove", "moderate", "describe"] as const;
export type PartName = (typeof partNames)[number];

/** The answer of GET /control-messages/:id/checkgroups. */
export interface Comparison {
  readonly message: ControlMessage;
  readonly mark: string;
  readonly listed: number;
  readonly skipped: number;
  /** The groups as they would be. */
  readonly add: readonly Group[];
  /** These and the next as they are. */
  readonly remove: readonly Group[];
  readonly moderate: readonly Group[];
  readonly describe: readonly { readonly name: string; readonly before?: string; readonly after: string }[];
  readonly descriptions_left_out: readonly string[];
}

/** A change as the page shows it. A field that says nothing is empty. */
export interface Change {
  /** As gonn has it. No other change of the part has it. */
  readonly name: string;
  readonly shown: string;
  /** What is before the arrow, or all that there is to say. */
  readonly before: string;
  readonly after: string;
  readonly description: string;
  /** All of it in lower case, for the filter. */
  readonly search: string;
}

export type Changes = Readonly<Record<PartName, readonly Change[]>>;
/** The names of the ticked changes. */
export type Picks = Readonly<Record<PartName, ReadonlySet<string>>>;

/** Something for each part. */
export function eachPart<T>(make: (part: PartName) => T): Record<PartName, T> {
  return { add: make("add"), remove: make("remove"), moderate: make("moderate"), describe: make("describe") };
}

const moderation = ({ moderated, submission }: Group) => (moderated ? `moderated${submission === "plain" ? " (plain)" : ""}` : "unmoderated");

function change(name: string, before: string, after: string, description = ""): Change {
  const texts = [name, before, after, description].map(visible) as [string, string, string, string];
  return { name, shown: texts[0], before: texts[1], after: texts[2], description: texts[3], search: texts.join("\n").toLowerCase() };
}

export function changesOf({ add, remove, moderate, describe }: Comparison): Changes {
  const whole = (group: Group) => change(group.name, group.moderated ? moderation(group) : "", "", group.description);
  return {
    add: add.map(whole),
    remove: remove.map(whole),
    moderate: moderate.map((group) => change(group.name, moderation(group), group.moderated ? "unmoderated" : "moderated", group.description)),
    describe: describe.map(({ name, before, after }) => change(name, before || "no description", after)),
  };
}

const namesOf = (changes: readonly Change[]) => new Set(changes.map(({ name }) => name));

/** All but the removals. */
export function firstPicks(changes: Changes): Picks {
  return eachPart((part) => (part === "remove" ? new Set<string>() : namesOf(changes[part])));
}

/** The changes that have all words of the filter. */
export function found(changes: readonly Change[], filter: string): readonly Change[] {
  const words = filter.toLowerCase().split(/\s+/).filter(Boolean);
  return words.length === 0 ? changes : changes.filter(({ search }) => words.every((word) => search.includes(word)));
}

/** Ticks some changes, or takes the ticks away. All others stay as they are. */
export function pick(picks: Picks, part: PartName, changes: readonly Change[], ticked: boolean): Picks {
  const next = new Set(picks[part]);
  for (const { name } of changes) {
    if (ticked) {
      next.add(name);
    } else {
      next.delete(name);
    }
  }
  return { ...picks, [part]: next };
}

export interface Counts extends Record<PartName, number> {
  readonly left_out: number;
}

export function countsOf(changes: Changes, picks: Picks): Counts {
  const counts = eachPart((part) => picks[part].size);
  return { ...counts, left_out: partNames.reduce((sum, part) => sum + changes[part].length - counts[part], 0) };
}

export const chosenOf = (counts: Counts) => partNames.reduce((sum, part) => sum + counts[part], 0);

/** What the page sends: for each part the ticked names or the others, whichever are fewer. gonn refuses if the counts are not those of the choice. */
export function choiceOf(mark: string, changes: Changes, picks: Picks) {
  const choice = eachPart((part) => {
    const names = changes[part].map(({ name }) => name);
    const ticked = picks[part];
    return ticked.size * 2 > names.length ? { except: names.filter((name) => !ticked.has(name)) } : { only: names.filter((name) => ticked.has(name)) };
  });
  return { mark, choice, counts: countsOf(changes, picks) };
}

/** What a page works on: a comparison, and what is ticked in it. */
export interface Work {
  readonly comparison: Comparison;
  readonly changes: Changes;
  readonly picks: Picks;
  /** How it differs from the one before, if there was another. */
  readonly news?: News;
}

export interface News {
  /** The changes that are new or say something else. They have the tick that they begin with. */
  readonly fresh: readonly { readonly part: PartName; readonly change: Change }[];
  readonly gone: number;
}

/** Begins with a comparison, or goes on with another one: what is the same in both keeps its tick or its lack of one. */
export function workOn(comparison: Comparison, before?: Work): Work {
  if (before?.comparison.mark === comparison.mark) {
    return { comparison, changes: before.changes, picks: before.picks };
  }
  const changes = changesOf(comparison);
  const first = firstPicks(changes);
  if (!before) {
    return { comparison, changes, picks: first };
  }
  const fresh: { part: PartName; change: Change }[] = [];
  let gone = 0;
  const picks = eachPart((part) => {
    const old = new Map(before.changes[part].map((change) => [change.name, change]));
    const ticked = new Set<string>();
    for (const change of changes[part]) {
      const last = old.get(change.name);
      const same = last?.before === change.before && last.after === change.after && last.description === change.description;
      if (!same) {
        fresh.push({ part, change });
      }
      old.delete(change.name);
      if ((same ? before.picks : first)[part].has(change.name)) {
        ticked.add(change.name);
      }
    }
    gone += old.size;
    return ticked;
  });
  return { comparison, changes, picks, news: { fresh, gone } };
}

/** The first names, and how many more there are. */
export function someNames(names: readonly string[], most = 10): string {
  return names.slice(0, most).join(", ") + (names.length > most ? ` and ${(names.length - most).toLocaleString("en")} more` : "");
}
