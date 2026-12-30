// The answer of GET /spam, which has what gonn spam status prints, and its words.

import type { Params } from "./place";
import { numberText, plural } from "./words";

export interface SpamFilter {
  readonly checks: readonly Check[];
  readonly rule_hits: Recent;
  readonly exempt_moderated: boolean;
  /** Only for full access, like `most_hits` and `account`. */
  readonly binary_groups?: string;
  /** Those that run now. `largest` has 20 at most. */
  readonly floods: { readonly running: number; readonly largest: readonly Flood[] };
  /** `over` are past their last day. `most_hits` has the names of those with a history. */
  readonly rules: { readonly total: number; readonly over: number; readonly most_hits?: readonly string[] };
  /** All that may send articles, those with the most hits since the start first. */
  readonly peers: readonly { readonly name: string; readonly reported: number; readonly dropped: number }[];
  /** Only for full access. It is null unless gonn drops articles and has no place for the copies. */
  readonly without_copies?: UncopiedDrop | null;
}

/** What drops articles without a place for the copies: a check, or else a rule. */
export interface UncopiedDrop {
  readonly check: string;
  readonly rule: string;
  /** Why there is no place. */
  readonly reason: string;
}

/** The answer of GET /spam/drop: what a check or a rule needs before it drops. */
export interface DropPlan {
  readonly buffer_bytes: number;
  /** What the command asks before it makes the buffer, or "" if there is one. */
  readonly question: string;
  /** The site carries a group called spam, so there are no copies. */
  readonly no_copies: boolean;
}

export interface Check {
  readonly check: string;
  readonly mode: string;
  readonly limits: readonly { readonly setting: string; readonly value: number }[];
  readonly hits: Recent;
}

/** Hits in full hours, with the one that runs. The dropped ones are among the others. */
export interface Recent {
  readonly last_day: number;
  readonly last_week: number;
  readonly dropped_last_day: number;
  readonly dropped_last_week: number;
}

export interface Flood {
  readonly check: string;
  /** Who sent the first article. It is empty if that was a reader. */
  readonly peer: string;
  readonly account?: string;
  readonly first: string;
  readonly last: string;
  /** Those above the limit, and how many of them did not get in. */
  readonly articles: number;
  readonly dropped: number;
  readonly drops_now: boolean;
  readonly limit: number;
}

/** What each check finds. `rule` stands for all rules together. */
const finds: Readonly<Record<string, string>> = {
  crosspost: "an article in too many groups",
  binary: "a file in a group for text",
  body: "the same text again",
  sender: "the same sender and subject again",
  host: "the same author again",
  rule: "what your rules describe",
};

export const findsText = (check: string): string => finds[check] ?? "";

/** The limits of a check in words, such as "more than 5 articles, or 10 follow-ups". */
export function limitText({ check, limits }: Pick<Check, "check" | "limits">): string {
  const [first, second] = limits;
  if (first === undefined) {
    return "";
  }
  return `more than ${plural(first.value, check === "crosspost" ? "group" : "article")}${second ? `, or ${plural(second.value, "follow-up")}` : ""}`;
}

/** Reported and dropped hits apart. */
export function apart(hits: number, dropped: number): readonly string[] {
  return hits === 0 ? ["none"] : [
    ...(hits > dropped ? [`${numberText(hits - dropped)} reported`] : []),
    ...(dropped > 0 ? [`${numberText(dropped)} dropped`] : []),
  ];
}

/** The checks that count the same thing from all senders together. The others, and each rule, have a flood of their own for each sender. */
const fromAll: readonly string[] = ["body", "sender", "host"];

/** The filters of the list with the hits of a flood. Its first sender may have sent none of those that the list still has. */
export const hitsOfFlood = ({ check, peer, account }: Flood): Params => (fromAll.includes(check) ? { check } : { check, peer, account: account ?? "" });

/** What becomes of the articles of a flood. */
export function fateText({ articles, dropped, drops_now }: Flood): string {
  return drops_now
    ? dropped === articles ? "all dropped" : `now dropped, after ${numberText(articles - dropped)} got through`
    : dropped === 0 ? "they get through" : `they get through, after ${numberText(dropped)} dropped`;
}

/** What to know if the filter finds nothing, or "" if it did. */
export function quietText({ checks, rule_hits, rules }: SpamFilter): string {
  const working = rules.total - rules.over;
  if (checks.every(({ mode }) => mode === "off")) {
    return `All checks are off. ${working > 0
      ? `Only your ${plural(working, "rule")} still ${working === 1 ? "looks" : "look"} at articles.`
      : "There is no rule in force either, so nothing looks for spam."}`;
  }
  if (rule_hits.last_week > 0 || checks.some(({ hits }) => hits.last_week > 0)) {
    return "";
  }
  return "No hits in the last week. The filter looks at each article that peers send and readers post, and waits for one that is above a limit or fits a rule. It counts the first copies of a text before it calls them a flood.";
}
