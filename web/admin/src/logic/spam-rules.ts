// The rules of the spam filter: the answers of the calls below /spam/rules, and the words
// for them. Strangers write the articles, so every text of one goes through `visible`.

import type { Marked } from "./app";
import type { Params } from "./place";
import { clock } from "./time";
import { numberText } from "./words";

/** The state of a rule: what the file has of it. */
export interface Rule {
  readonly name: string;
  readonly field: string;
  readonly pattern: string;
  readonly action: string;
  readonly groups: string;
  readonly comment: string;
  /** The last day on which it works, such as 2027-01-31, or "". */
  readonly until: string;
}

/** What changes by itself. */
export interface RuleNow {
  readonly over: boolean;
  readonly hits: number;
  readonly last_hit: string | null;
}

export interface ShownRule extends Marked<Rule> {
  readonly state: Rule;
  readonly now: RuleNow;
}

/** The answer of GET /spam/rules, in the order of the file. */
export interface RuleList {
  readonly rules: readonly ShownRule[];
  readonly articles_cut: number;
}

/** A part of a text, as JavaScript counts. */
export interface Place {
  readonly start: number;
  readonly end: number;
}

/** The answer of POST /spam/rules/check. */
export interface RuleCheck {
  readonly valid: boolean;
  readonly problems: readonly { readonly part: string; readonly text: string; readonly place: Place | null }[];
  readonly notes: readonly string[];
  /** null if there was none, or if the rule cannot be tried. */
  readonly article: CheckedArticle | null;
}

export interface CheckedArticle {
  /** Why gonn could not look at it. Then the rest says nothing. */
  readonly problem?: string;
  readonly in_groups: boolean;
  readonly exempt: boolean;
  /** What the rule looks at, or a part of it. */
  readonly text: string;
  readonly before: boolean;
  readonly after: boolean;
  readonly place: Place | null;
}

export type RuleQuestion = Rule & { readonly message_id?: string; readonly article?: string };

/** The largest article for a check, as gonn has it. */
export const largestArticle = 256 * 1024;

export const rulePath = (name: string): string => `/spam/rules/${encodeURIComponent(name)}`;

export const fields: readonly (readonly [string, string])[] = [
  ["from", "The sender (From)"], ["subject", "The subject"], ["body", "The text"], ["url", "Each web address in the text"],
  ["host", "The host that posted it"], ["path", "The way it came (Path)"],
];

export const actions: readonly (readonly [string, string])[] = [
  ["report", "Report: only count what it finds"],
  ["drop", "Drop: keep it out of its groups"],
  ["accept", "Accept: let it past the whole filter"],
];

/** What the form begins with. The values come from the address, so a link can fill it in. */
export function newRule(query: Params): Rule {
  return filledIn({ name: query.name ?? "", field: "subject", pattern: "", action: "report", groups: "", comment: "", until: "" }, query);
}

/** A rule with the values of the address, if that has a pattern or fills in a new rule. Field, pattern and groups go together. */
export function filledIn(rule: Rule, { field = "", pattern = "", groups = "", action = "", comment = rule.comment, until = "" }: Params): Rule {
  const known = (list: readonly (readonly [string, string])[], value: string, other: string) => (list.some(([each]) => each === value) ? value : other);
  return {
    name: rule.name, field: known(fields, field, rule.field), pattern, groups, action: known(actions, action, rule.action), comment,
    until: /^\d{4}-\d\d-\d\d$/.test(until) ? until : rule.until,
  };
}

/** What the address has while somebody looks at a hit of a try, so that the way back leads to the same form. The name is only for a new rule. */
export const inAddress = ({ name, ...parts }: Rule, isNew: boolean): Params => ({ ...parts, name: isNew ? name : "" });

/** Takes all of it out of the address. */
export const outOfAddress: Params = { name: "", field: "", pattern: "", groups: "", action: "", comment: "", until: "" };

/**
 * The form in which a rule was tried: all that decides which articles it finds. A try
 * says nothing about a rule that finds others.
 */
export const triedForm = ({ field, pattern, groups }: Pick<Rule, "field" | "pattern" | "groups">): string => JSON.stringify([field, pattern, groups]);

/** What to say before a rule is saved that acts on articles and was not tried like this, or "". `saved` is the rule that gonn has. */
export function untriedText(rule: Rule, saved: Rule | undefined, tried: boolean): string {
  if (rule.action === "report" || tried || (saved?.action === rule.action && triedForm(saved) === triedForm(rule))) {
    return "";
  }
  return `This rule was not tried on the stored articles in this form. ${rule.action === "drop"
    ? "It keeps every article that it fits out of its groups, also those that you want."
    : "Every article that it fits gets past all checks and all other rules."} If you save it as “report” first, its hits show what it finds.`;
}

/** What a change does to the count of hits, or "". gonn keeps it as long as the rule finds the same. */
export function countText(rule: Rule, saved: Rule | undefined): string {
  return saved && triedForm(saved) !== triedForm(rule) ? "The rule finds other articles then, so its hits count from 0 again." : "";
}

/** The rules that the list shows. */
export function rulesOf(rules: readonly ShownRule[], which: string): readonly ShownRule[] {
  return which === "never" ? rules.filter(({ now }) => now.hits === 0) : which === "over" ? rules.filter(({ now }) => now.over) : rules;
}

export const untilText = ({ state: { until }, now: { over } }: ShownRule): string => (until === "" ? "–" : over ? `${until}, over` : until);

export const lastHitText = ({ last_hit }: RuleNow, now: number): string => (last_hit === null ? "never" : clock(Date.parse(last_hit), now));

/** What cut articles mean, or "" without any. */
export function cutText(cut: number): string {
  return cut === 0 ? "" : `${numberText(cut)} ${cut === 1 ? "article was" : "articles were"} not tried against all rules since gonn started, since that would have taken too much work. The rules at the end are left out first.`;
}

/** What a check of an article found, in words. */
export function articleText({ problem, in_groups, exempt, text, place }: CheckedArticle): string {
  if (problem) {
    return problem;
  }
  if (!place) {
    return text === "" ? "The rule does not fit: the article has nothing in this field." : "The rule does not fit. It looked at this:";
  }
  return !in_groups ? "The pattern fits, but the article is for none of the groups of this rule."
    : exempt ? "The pattern fits, but the filter does not look at articles for moderated groups."
    : place.start === place.end ? "The rule fits at the marked place." : "The rule fits. This is the first part that does:";
}

/** The part of a text around a place, cut so that no character is broken. */
export function around(text: string, { start, end }: Place, most: number): { before: string; marked: string; after: string } {
  const whole = (at: number) => (at > 0 && at < text.length && /[\udc00-\udfff]/.test(text[at]!) && /[\ud800-\udbff]/.test(text[at - 1]!) ? at - 1 : at);
  const [from, to] = [whole(Math.max(0, start - most)), whole(Math.min(text.length, end + most))];
  return { before: `${from > 0 ? "…" : ""}${text.slice(from, start)}`, marked: text.slice(start, end), after: `${text.slice(end, to)}${to < text.length ? "…" : ""}` };
}
