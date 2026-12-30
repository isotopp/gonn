// The metabufs, their buffers and the rules: GET /storage (internal/adminapi/storage.go),
// and what a page says about them.

import { valueText } from "../../../shared/charts/chart";

export interface StorageAnswer {
  readonly metabufs: readonly Metabuf[];
  /** null if the staged changes cannot be read. `rules_error` says why. */
  readonly rules: Rules | null;
  readonly rules_error?: string;
}

export interface Metabuf {
  readonly name: string;
  /** null until gonn has counted. */
  readonly articles: number | null;
  readonly oldest: { readonly arrived: string } | null;
  readonly oldest_error?: string;
  readonly current_member_error?: string;
  /** What articles in the active buffers can fill, and do fill. */
  readonly size_bytes: number;
  readonly used_bytes: number;
  readonly keeps: Keeps;
  readonly buffers: readonly Buffer[];
}

export interface Keeps {
  readonly days: number | null;
  readonly why?: string;
  readonly filling: boolean;
  readonly resized: boolean;
  readonly retired: boolean;
}

export interface Buffer {
  readonly name: string;
  readonly state: string;
  readonly capacity_bytes: number;
  readonly used_bytes: number;
  readonly data_bytes: number;
  readonly articles: number | null;
  readonly current: boolean;
  readonly auto_remove: boolean;
  readonly ready_for_removal: boolean | null;
  readonly oldest_error?: string;
  readonly newest_error?: string;
  readonly ready_for_removal_error?: string;
  /** A metabuf names it, and gonn does not have it. */
  readonly missing?: boolean;
  /** Why gonn has given it up until a restart. */
  readonly failed?: string;
}

/** As gonn storage rule list has it. */
export interface Rules {
  readonly active: Configuration;
  /** What gonn storage sync would make of it, or null if nothing is staged. */
  readonly proposed: Configuration | null;
}

export interface Configuration {
  readonly rules: readonly Rule[];
  readonly metabufs: readonly { readonly name: string; readonly members: readonly string[] }[];
  readonly buffers: readonly StagedBuffer[];
}

export interface StagedBuffer {
  readonly name: string;
  readonly capacity_bytes: number | null;
  readonly capacity_bytes_error?: string;
  readonly state: string;
}

/** The answer of GET /storage/plan: what applying the staged changes would do now. */
export interface StoragePlan {
  /** Stands for the storage and what is staged. It goes along when somebody applies or drops that. */
  readonly shown: string;
  /** null if the staged changes cannot be read. */
  readonly rules: Rules | null;
  readonly makes: readonly { readonly name: string; readonly metabuf: string; readonly bytes: number }[];
  readonly bytes: number;
  readonly makes_metabufs: readonly string[];
  readonly deletes_metabufs: readonly string[];
  /** Why gonn would refuse it. */
  readonly refusal?: string;
  /** null if gonn cannot read it. */
  readonly free_bytes: number | null;
  /** With less free than this, gonn takes no more articles. */
  readonly keep_free_bytes: number;
}

// The state of one thing, as its mark covers it. That of a rule or metabuf is the staged one.

export interface RuleState extends Rule {
  /** The rule after it, or "" for the last. */
  readonly before: string;
}

export interface MetabufState {
  readonly name: string;
  readonly members: readonly string[];
}

export interface BufferState extends StagedBuffer {
  readonly auto_remove: boolean;
  readonly metabuf: string;
}

/** The answer of GET /storage/buffers/{name}. */
export interface OneBuffer {
  readonly mark: string;
  readonly state: BufferState;
  /** null if the buffer is only staged. */
  readonly now: { readonly articles: number | null; readonly ready_for_removal: boolean | null; readonly current: boolean } | null;
}

export const rulePath = (name: string) => `/storage/rules/${encodeURIComponent(name)}`;
export const metabufPath = (name: string) => `/storage/metabufs/${encodeURIComponent(name)}`;
export const buffersPath = (name: string) => `/storage/buffers/${encodeURIComponent(name)}`;

/** A name that gonn takes for a rule, metabuf or buffer, for the attribute "pattern". internal/storage/testdata/names.json is for both. */
export const namePattern = "[A-Za-z0-9][A-Za-z0-9._\\-]{0,127}";
/** Those of gonn storage buffer add. */
export const units = ["GiB", "MiB", "KiB"] as const;

export interface Rule {
  readonly name: string;
  readonly groups: string;
  /** A metabuf, or "trash". */
  readonly to: string;
}

/** The metabufs that gonn fills by itself, with what they are for and what is lost without a buffer. No rule may name them. */
export const ownMetabufs: ReadonlyMap<string, { readonly use: string; readonly without: string }> = new Map([
  ["junk", { use: "Only for articles whose groups are all unknown.", without: "gonn no longer keeps articles for unknown groups" }],
  ["spam", { use: "Only for copies of what the spam filter drops.", without: "gonn no longer keeps copies of what the spam filter drops" }],
]);
export const trash = "trash";

const whole = new Intl.NumberFormat("en-GB");
const plural = (count: number, one: string) => `${whole.format(count)} ${one}${count === 1 ? "" : "s"}`;

/** An estimate, as exact as it can be: "about 8 hours", "about 2.5 days", "about 120 days". */
export function aboutDays(days: number): string {
  if (days > 1000) {
    return "more than 1,000 days";
  }
  if (days < 0.95) {
    const hours = Math.round(days * 24);
    return hours < 1 ? "less than an hour" : `about ${plural(hours, "hour")}`;
  }
  // A half below ten, and two digits above.
  const step = days < 9.75 ? 0.5 : days < 99.5 ? 1 : 10;
  return `about ${plural(Math.round(days / step) * step, "day")}`;
}

/** How long a metabuf keeps articles, and what there is to say about that. */
export function keepsText({ days, why, filling, resized, retired }: Keeps): { readonly text: string; readonly notes: readonly string[] } {
  switch (why) {
    case "no_active_buffer": return { text: "Takes no articles", notes: ["It has no active buffer."] };
    case "idle": return { text: "For ever", notes: ["Nothing came in the last day, so nothing is overwritten."] };
    case "added": return { text: "Not known yet", notes: ["It is new. gonn needs a day to measure what comes."] };
  }
  if (days === null) {
    return { text: "Not known yet", notes: ["gonn has not measured a whole day yet."] };
  }
  const notes = [];
  if (filling) {
    notes.push("Once it is full. Until then, nothing goes.");
  }
  if (resized) {
    notes.push("Its size changed in the last day.");
  }
  if (retired) {
    notes.push("Without the retired buffers, which only empty.");
  }
  return { text: aboutDays(days).replace(/^./, (letter) => letter.toUpperCase()), notes };
}

/** How much of it is in use. "100 %" is only for all. */
export function fillText(used: number, size: number): string {
  if (size === 0) {
    return "–";
  }
  const share = (100 * used) / size;
  return share > 0 && share < 1 ? "< 1 %" : `${share >= 99.95 ? 100 : Math.min(99, Math.round(share))} %`;
}

/** A size to read. What a setting has is exact instead: exactSizeText in settings.ts. */
export const sizeText = (bytes: number) => valueText(bytes, "bytes");
export const countText = (count: number | null) => (count === null ? "uncounted" : whole.format(count));

/** The state of a buffer in the words of gonn storage buffer list, and whether it is trouble. */
export function buffersState({ state, current, auto_remove, ready_for_removal, missing, failed }: Buffer): readonly { readonly text: string; readonly kind?: "on" | "bad" }[] {
  if (missing) {
    return [{ text: "missing", kind: "bad" }];
  }
  return [
    ...(failed ? [{ text: "failed", kind: "bad" } as const] : []),
    ...(current ? [{ text: "current", kind: "on" } as const] : []),
    ...(state === "retired" ? [{ text: "retired" }] : []),
    ...(auto_remove ? [{ text: "auto-remove" }] : []),
    ...(ready_for_removal ? [{ text: "ready for removal" }] : []),
  ];
}

/** What gonn could not read, in the words of gonn stats. */
export function troublesOf(metabuf: Metabuf): readonly { readonly about: string; readonly text: string }[] {
  const unknown = (about: string, what: string, error: string | undefined) => (error ? [{ about, text: `${what}: unknown (${error})` }] : []);
  return [
    ...unknown(metabuf.name, "current member", metabuf.current_member_error),
    ...metabuf.buffers.flatMap((buffer) => [
      ...(buffer.missing ? [{ about: buffer.name, text: "The metabuf names this buffer, but gonn does not have it." }] : []),
      ...(buffer.failed ? [{ about: buffer.name, text: buffer.failed }] : []),
      ...unknown(buffer.name, "oldest article", buffer.oldest_error),
      ...unknown(buffer.name, "newest article", buffer.newest_error),
      ...unknown(buffer.name, "ready for removal", buffer.ready_for_removal_error),
    ]),
  ];
}

/** A rule as it is, with what is staged for it. */
export interface RuleRow {
  /** The rule as it will be, or as it is if it goes. */
  readonly rule: Rule;
  /** What it is now, if that is something else. */
  readonly now?: Rule;
  readonly staged?: "new" | "changed" | "moved" | "removed";
  /** Whether a changed or moved one is before or after others than now. */
  readonly moved?: boolean;
  /** Its place now, and after the sync. The first is 1. */
  readonly place?: number;
  readonly next?: number;
  /** Whether it takes what no other rule takes. */
  readonly rest: boolean;
}

/** The rules in their order after the sync. Those that go stand where they are now. */
export function ruleRows({ active, proposed }: Rules): readonly RuleRow[] {
  const isRest = (rules: readonly Rule[], at: number) => at === rules.length - 1 && rules[at]!.groups.trim() === "*";
  const old = active.rules;
  const next = proposed?.rules ?? old;
  const placeOf = (rules: readonly Rule[], name: string) => rules.findIndex((rule) => rule.name === name) + 1;
  const kept = inOrder(next.map(({ name }) => placeOf(old, name)).filter((place) => place > 0));
  const rows: RuleRow[] = next.map((rule, at) => {
    const place = placeOf(old, rule.name);
    const row = { rule, next: at + 1, rest: isRest(next, at) };
    if (place === 0) {
      return { ...row, staged: "new" };
    }
    const now = old[place - 1]!;
    const moved = kept.has(place) ? {} : { moved: true };
    if (now.groups !== rule.groups || now.to !== rule.to) {
      return { ...row, place, now, ...moved, staged: "changed" };
    }
    return { ...row, place, ...moved, ...(moved.moved ? { staged: "moved" as const } : {}) };
  });
  old.forEach((rule, at) => {
    if (placeOf(next, rule.name) === 0) {
      // After the rule that is before it now.
      const before = at === 0 ? -1 : rows.findIndex((row) => row.place === at);
      rows.splice(before + 1, 0, { rule, place: at + 1, staged: "removed", rest: isRest(old, at) });
    }
  });
  return rows;
}

/** The most numbers that are in rising order already. The others have moved. */
function inOrder(numbers: readonly number[]): ReadonlySet<number> {
  const best: number[][] = [];
  numbers.forEach((number, at) => {
    const before = best.filter((_, other) => other < at && numbers[other]! < number).reduce<number[]>((longest, one) => (one.length > longest.length ? one : longest), []);
    best.push([...before, number]);
  });
  return new Set(best.reduce<number[]>((longest, one) => (one.length > longest.length ? one : longest), []));
}

/** What is staged for the metabufs and buffers. Rules have theirs in RuleRow. */
export interface StagedSpace {
  readonly newMetabufs: readonly string[];
  readonly oldMetabufs: readonly string[];
  readonly newBuffers: readonly (StagedBuffer & { readonly metabuf: string })[];
  /** Buffers that the staged state lacks or has otherwise, as after an edit by hand. gonn refuses to sync that. */
  readonly wrongBuffers: readonly string[];
}

export function stagedSpace({ active, proposed }: Rules): StagedSpace {
  if (!proposed) {
    return { newMetabufs: [], oldMetabufs: [], newBuffers: [], wrongBuffers: [] };
  }
  const without = <T extends { readonly name: string }>(some: readonly T[], others: readonly { readonly name: string }[]) => some.filter(({ name }) => !others.some((other) => other.name === name));
  return {
    newMetabufs: without(proposed.metabufs, active.metabufs).map(({ name }) => name),
    oldMetabufs: without(active.metabufs, proposed.metabufs).map(({ name }) => name),
    newBuffers: without(proposed.buffers, active.buffers).map((buffer) => ({ ...buffer, metabuf: proposed.metabufs.find(({ members }) => members.includes(buffer.name))?.name ?? "" })),
    wrongBuffers: active.buffers.filter((now) => {
      const next = proposed.buffers.find(({ name }) => name === now.name);
      return !next || next.capacity_bytes !== now.capacity_bytes || next.state !== now.state;
    }).map(({ name }) => name),
  };
}

/** The metabufs that a rule may name: those that have a buffer to write to. */
export function choicesFor({ metabufs, buffers }: Configuration): readonly string[] {
  const active = new Set(buffers.filter(({ state }) => state === "active").map(({ name }) => name));
  return metabufs.filter(({ name, members }) => !ownMetabufs.has(name) && members.some((member) => active.has(member))).map(({ name }) => name);
}

/** What a drain costs. */
export function lostText(articles: number | null): string {
  switch (articles) {
    case null: return "All articles in it are lost at once. gonn has not counted them yet.";
    case 0: return "gonn counted no articles in it. Those that came since are lost at once.";
    case 1: return "1 article in it is lost at once.";
  }
  return `${whole.format(articles)} articles in it are lost at once.`;
}
