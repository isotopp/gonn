// The try of a rule on the stored articles, which is a job, and which form of a rule it
// was about.

import type { Job, JobDetails } from "./jobs";
import { addressOf } from "./place";
import { triedForm } from "./spam-rules";
import { clock } from "./time";
import { numberText, plural } from "./words";

export const tryKind = "spam.rule.try";

/** What a try was started with. The job shows it. */
export interface TryInput {
  /** The rule in whose form it was, or "" for a new one. */
  readonly rule: string;
  readonly field: string;
  readonly pattern: string;
  readonly groups: string;
  readonly days: number;
}

/** An article that the rule would hit. */
export interface TriedHit {
  readonly time: string;
  readonly message_id: string;
  readonly groups: readonly string[];
  readonly sender: string;
  readonly subject: string;
}

/** The numbers of a try that came to its end. */
export interface TryAnswer {
  readonly since: string;
  readonly articles: number;
  readonly exempt: number;
  readonly unreadable: number;
  readonly found: number;
}

export type Try = JobDetails<TriedHit, TryAnswer>;

/** How far back a try goes if nobody says otherwise, and at most, as with the command. */
export const usualDays = 7;
export const mostDays = 3650;

/** The days that somebody typed, or undefined if they are none. */
export function daysOf(typed: string): number | undefined {
  const days = /^\s*\d{1,4}\s*$/.test(typed) ? Number(typed) : 0;
  return days >= 1 && days <= mostDays ? days : undefined;
}

export const tryOf = (job: Job): TryInput | undefined => (job.kind === tryKind ? job.input as TryInput | undefined : undefined);

/** The form of the rule (triedForm) that a job has tried, or undefined for another job. */
export function formOf(job: Job): string | undefined {
  const input = tryOf(job);
  return input && triedForm(input);
}

/** The form with the rule as it was tried. */
export function formAddress({ rule, field, pattern, groups }: TryInput): string {
  return rule ? addressOf("/spam/rules/:rule", { rule }, { field, pattern, groups }) : addressOf("/spam/new-rule", {}, { field, pattern, groups });
}

export const periodText = (days: number): string => (days === 1 ? "the last day" : `the last ${numberText(days)} days`);

/** What came of a try, or what has so far. */
export function tryText({ state, answer, progress, result_count, input }: Try, now: number): string {
  const period = periodText((input as TryInput).days);
  const looked = progress?.done ?? 0;
  switch (state) {
    case "running":
      return `gonn looks at the articles of ${period}, the latest first.${result_count === 0 ? " There is no hit yet." : ""}`;
    case "done": {
      if (!answer) {
        return ""; // It is on its way.
      }
      const { articles, exempt, unreadable, found, since } = answer;
      return [
        `The rule fits ${found === 0 ? "none" : numberText(found)} of ${plural(articles, "article")} that arrived since ${clock(Date.parse(since), now)}.`,
        exempt > 0 && `${numberText(exempt)} of them cannot be hit, since the filter leaves out articles for moderated groups.`,
        unreadable > 0 && `${numberText(unreadable)} more could not be read.`,
        "This form of the rule counts as tried.",
      ].filter(Boolean).join(" ");
    }
    case "stopped":
      return `gonn had looked at ${plural(looked, "article")}, the latest ones. Nobody knows what the rule finds in the older ones, so this does not count as tried. To look at fewer, choose fewer days.`;
    default:
      return `It did not come to its end, so this does not count as tried.`;
  }
}
