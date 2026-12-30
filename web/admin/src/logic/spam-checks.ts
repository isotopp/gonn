// The settings of the spam filter, and what the page says before they change.
// internal/adminapi/spam_checks.go has the calls.

import { findsText } from "./spam";
import { numberText, plural } from "./words";

/** The state of GET /spam/settings: each setting by its key in site.yaml, as a text. */
export interface SpamSettings {
  readonly values: Settings;
  readonly defaults: Settings;
  /** The flag or variable of a setting that has one. It beats site.yaml, so a change does nothing. */
  readonly set_by: Settings;
}

type Settings = Readonly<Record<string, string>>;

/** The answer of GET /spam/settings/{setting}/limit. */
export interface LimitTrial {
  readonly setting: string;
  readonly value: number;
  /** The present value. */
  readonly limit: number;
  /** The hits of the limit that gonn remembers. A flood counts with all of them. */
  readonly hits: number;
  readonly above: number;
  /** So many more may be above it. */
  readonly unsure: number;
  /** Some of the hits come from a time when the limit was above the value. */
  readonly higher_limit: boolean;
}

/** The answer of GET /spam/drop. */
export interface DropPlan {
  readonly buffer_bytes: number;
  /** What the command asks before it makes the buffer, or "" if there is one. */
  readonly question: string;
  /** The site carries a group called spam, so there are no copies. */
  readonly no_copies: boolean;
}

/** What the page reads of GET /spam/checks/{check}/latest. All texts are from strangers. */
export interface LatestHits {
  readonly found: number;
  readonly hits: readonly {
    readonly time: string;
    readonly message_id: string;
    readonly count: number;
    readonly limit: number;
    readonly result: string;
    readonly peer: string;
    readonly account: string;
    /** null if the article is gone, or cannot be read. */
    readonly sender: string | null;
    readonly subject: string | null;
  }[];
}

export interface CheckForm {
  readonly check: string;
  readonly finds: string;
  readonly limits: readonly { readonly setting: string; readonly label: string; readonly hint: string }[];
  /** It also looks at what readers post. */
  readonly posts: boolean;
}

export const checkForms: readonly CheckForm[] = ([
  { check: "body", posts: true, limits: [
    { setting: "spam.body-limit", label: "Articles with the same text", hint: "One more is a hit." },
    { setting: "spam.body-followup-limit", label: "The same for follow-ups", hint: "Answers to other articles are more often alike." },
  ] },
  { check: "sender", posts: false, limits: [{ setting: "spam.sender-limit", label: "Articles with the same sender, subject and number of lines", hint: "One more is a hit." }] },
  { check: "host", posts: false, limits: [{ setting: "spam.host-limit", label: "Articles with the same author and number of lines", hint: "The author is what the posting site says of them. One more is a hit." }] },
  { check: "crosspost", posts: false, limits: [{ setting: "spam.crosspost-limit", label: "Groups in one article", hint: "One more is a hit." }] },
  { check: "binary", posts: true, limits: [] },
] as const).map((form) => ({ ...form, finds: findsText(form.check) }));

export const modes = [
  ["off", "off: the check does not run"],
  ["report", "report: it enters a hit, and the article gets in"],
  ["drop", "drop: the article does not get in"],
] as const;

export type Mode = typeof modes[number][0];

export const modeOf = (check: string) => `spam.${check}`;
export const settingPath = (setting: string) => `/spam/settings/${setting}`;

/** The names of the settings, for what somebody else has changed. */
export const spamSettingNames: Readonly<Record<string, string>> = {
  ...Object.fromEntries(checkForms.flatMap(({ check, limits }) => [
    [`values.${modeOf(check)}`, `${check}: mode`],
    ...limits.map(({ setting, label }) => [`values.${setting}`, `${check}: ${label}`]),
  ])),
  "values.spam.binary-groups": "Groups that take binaries",
  "values.spam.exempt-moderated": "Moderated groups are exempt",
};

/** What is wrong with a limit, or "". */
export function limitProblem(text: string): string {
  return /^0*[1-9]\d{0,8}$/.test(text.trim()) ? "" : "A whole number from 1.";
}

/** What another limit would have meant, in sentences. `together` says that the check has two limits, which are the same now. */
export function trialText({ value, limit, hits, above, unsure, higher_limit }: LimitTrial, { off = false, together = false } = {}): string[] {
  const notes = [
    ...(together && hits > 0 ? ["Articles and follow-ups are counted together, since both have the same limit now."] : []),
    ...(off ? ["The check is off, so no new hits come."] : []),
  ];
  const known = plural(hits, "hit");
  // Some of the hits can be from before a change of the limit. Then they need not be
  // above the present one, or gonn does not know which of two limits they were above.
  const sure = plural(above, "hit");
  const maybe = unsure > 0 ? [`For ${numberText(unsure)} more, gonn cannot tell.`] : [];
  const higher = higher_limit ? ["The limit was higher for a part of the time, so there may have been more."] : [];
  if (value === limit) {
    const none = unsure > 0 ? "no hits that are surely" : "no hits";
    return [`This is the limit now. gonn remembers ${above === 0 ? none : sure} above it.`, ...maybe, ...higher, ...notes];
  }
  if (value < limit) {
    return [
      `gonn has no numbers for a lower limit: it does not remember what was between ${numberText(value)} and ${numberText(limit)}.`,
      above === 0 ? "It remembers no hits that are surely above the lower one either."
        : `The ${sure} above ${numberText(value)} that it remembers would be ${above === 1 ? "one" : "hits"} too, and others would come on top.`,
      ...maybe, ...notes,
    ];
  }
  if (hits + unsure === 0) {
    return ["gonn remembers no hits of this limit, so it cannot say what this would have meant.", ...notes];
  }
  return [
    hits === 0 ? "gonn remembers no hits that surely belong to this limit."
      : above === 0 ? `Of the ${known} that gonn remembers, none is above ${numberText(value)}.`
      : `Of the ${known} that gonn remembers, ${numberText(above)} ${above === 1 ? "is" : "are"} above ${numberText(value)} and would still be ${above === 1 ? "one" : "hits"}.`,
    ...maybe,
    ...higher,
    ...notes,
  ];
}

/** Who sent the article of a hit. */
export const hitSource = ({ peer, account }: { readonly peer: string; readonly account: string }) => (account !== "" ? `${account}, a reader` : peer);
