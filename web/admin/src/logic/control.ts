// The group control messages that wait for a decision. Strangers wrote them, so every
// text of one goes through `visible` and is shown as text.

import type { App, Marked } from "./app";
import { ApiError, errorText } from "./api";

/** A group as the site carries it, or as it would after an approval. */
export interface Group {
  readonly name: string;
  readonly moderated: boolean;
  readonly submission?: string;
  readonly description?: string;
}

/** The state of a message, as in GET /control-messages. */
export interface ControlMessage {
  readonly message_id: string;
  readonly command: string;
  readonly scope: string;
  /** How many hierarchies a scope has of which `scope` has only the first. The page of a message has all, and so no number. */
  readonly scope_count?: number;
  readonly moderated: boolean;
  readonly description?: string;
  readonly serial?: string;
  readonly new_hierarchies?: readonly string[];
  /** The same for `new_hierarchies`. */
  readonly new_hierarchies_count?: number;
  readonly signature: { readonly state: string; readonly key?: string; readonly reason?: string };
  readonly sender?: string;
  readonly posted?: string;
  readonly received?: string;
  readonly signed?: string;
  /** What approving it does now. A checkgroups has none. */
  readonly effect?: { readonly kind: string; readonly before?: Group; readonly after?: Group; readonly refused?: string };
}

/** A message that waits: its state is there. */
export interface Waiting extends Marked<ControlMessage> {
  readonly state: ControlMessage;
}

/** The answer of GET /control-messages. `messages` has the first of the `count`. */
export interface ControlMessages {
  readonly count: number;
  readonly messages: readonly Waiting[];
  /** The last checkgroups applied for each scope. `serial` is "" without one, and `signed` is left out if it is not known. */
  readonly applied_checkgroups: readonly { readonly scope: string; readonly serial: string; readonly signed?: string }[];
}

/** The answer of GET /control-messages/:id. */
export interface ControlDetails extends Waiting {
  readonly checkgroups?: { readonly listed: number; readonly skipped: number; readonly add: number; readonly remove: number; readonly moderate: number; readonly describe: number };
  readonly article: { readonly headers: readonly { readonly name: string; readonly value: string }[]; readonly text: string; readonly cut: boolean } | null;
  readonly article_error?: string;
}

/**
 * `genuine` is for one state only. `rejected` has a good signature that does not count.
 * Nobody knows who wrote the others: an `unproven` one has a signature that says nothing
 * here, and an `unsigned` one has none.
 */
export type Proof = "genuine" | "rejected" | "unproven" | "unsigned";

export interface SignatureWords {
  readonly proof: Proof;
  /** It stands before the label, so that the kinds differ without their colours. */
  readonly mark: string;
  readonly label: string;
  /** What the reference says about the state, and what to do. */
  readonly meaning: string;
}

const byOtherMeans = "Before you approve it, check it by other means, such as the lists that its hierarchy publishes.";

/** The states of a signature (docs/reference/cli.md#signatures). */
const signatures: Readonly<Record<string, SignatureWords>> = {
  "good signature": { proof: "genuine", mark: "✓", label: "Genuine",
    meaning: "It is signed with a key that is on, for groups that the key is good for. gonn left it to you for the reason below." },
  "key switched off": { proof: "rejected", mark: "✕", label: "Key switched off",
    meaning: "The signature is good, but its key is switched off at this site, so it does not count." },
  "wrong hierarchy": { proof: "rejected", mark: "✕", label: "Key is for other groups",
    meaning: "The signature is good, but its key is not for all groups of this message, so it does not count." },
  "unknown key": { proof: "unproven", mark: "?", label: "Unknown key",
    meaning: `It has a signature, but this site does not have the key. Anybody could have written it. ${byOtherMeans}` },
  "cannot be checked": { proof: "unproven", mark: "?", label: "Cannot be checked",
    meaning: `It has a signature that could not be judged. Anybody could have written it. ${byOtherMeans}` },
  unsigned: { proof: "unsigned", mark: "–", label: "Unsigned",
    meaning: `It has no signature. Anybody could have written it, under any name. ${byOtherMeans}` },
  "not checked": { proof: "unproven", mark: "?", label: "Not checked",
    meaning: `It was listed by a gonn that did not check signatures. Anybody could have written it. ${byOtherMeans}` },
};

/** The words for a state. One that this page does not know proves nothing. */
export function signatureWords(state: string): SignatureWords {
  return Object.hasOwn(signatures, state) ? signatures[state]!
    : { proof: "unproven", mark: "?", label: visible(state), meaning: `This page does not know this state. ${byOtherMeans}` };
}

// articletext.Visible in Go has the same rules and says why; testdata/visible.json there is for both.
const signs = String.raw`\u0600-\u0605\u06dd\u070f\u0890\u0891\u08e2\u{110bd}\u{110cd}`; // Of category Cf, but seen.
/** What is not seen and may have an effect. */
const unseen = new RegExp(String.raw`(?![${signs}])[\p{Cc}\p{Cf}\p{Default_Ignorable_Code_Point}\u2028\u2029\u2800]`, "gu");
/** The same without what a text may need: tab and line feed, U+00AD, U+200C and U+200D, and a variation selector after what takes one. */
const hidden = new RegExp([
  String.raw`(?![\t\n\u00ad\u200c\u200d\p{Variation_Selector}])${unseen.source}`,
  String.raw`(?<!(?=\p{Script=Mongolian})[^\p{Default_Ignorable_Code_Point}])[\u180b-\u180d\u180f]`,
  String.raw`(?<!\p{Script=Han})[\u{e0100}-\u{e01ef}]`,
  String.raw`(?<!\p{Script=Han}|[\u203c\u2049\u2139\u3030]|(?![\0-\x7f])[\p{So}\p{Sm}\p{Sk}])(?!(?<=[0-9#*])[\ufe00-\ufe0f]\u20e3)[\ufe00-\ufe0f]`,
].join("|"), "gu");

/** A text in which nothing acts without being seen: such characters are written as [U+202E], as gonn does in the text of a message. */
export const visible = (text: string): string => text.replace(hidden, numberOf);

/** A pattern, in which every such character counts, so all of them are written out. */
export const visiblePattern = (text: string): string => text.replace(unseen, numberOf);

const numberOf = (found: string) => `[U+${found.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}]`;

/** The command and what it is about, such as "newgroup comp.lang.zig". */
export function titleOf({ command, scope, scope_count, serial }: ControlMessage): string {
  return visible(`${command} ${namesOf(scope.split(" "), scope_count)}${serial ? ` #${serial}` : ""}`);
}

/** The names, and how many of `count` are not among them. */
export function namesOf(names: readonly string[], count = 0): string {
  return names.join(" ") + (count > names.length ? ` and ${(count - names.length).toLocaleString("en")} more` : "");
}

/** Why the signature is as it is, or else the key of a good one. It is "" if there is nothing to say. */
export function signatureDetail({ signature: { reason, key } }: ControlMessage): string {
  return visible(reason || (key ? `key ${key}` : ""));
}

/** What approving it does, in a few words. */
export function effectText({ scope, effect }: ControlMessage): string {
  const name = visible(scope);
  switch (effect?.kind) {
    case "add":
      return `Adds ${name}${effect.after?.moderated ? ", moderated" : ""}`;
    case "remove":
      return `Removes ${name}`;
    case "change": {
      const changed = groupChanges(effect.before, effect.after).map(({ field }) => field.toLowerCase());
      return `Changes ${name}: ${changed.join(", ")}`;
    }
    case "none":
      return "Changes nothing";
    case "refused":
      return "Cannot be approved";
    default:
      return effect ? visible(effect.kind) : "You choose its changes";
  }
}

export interface GroupChange {
  readonly field: string;
  readonly before: string;
  readonly after: string;
}

/** The fields of a group that differ. A group that is not carried has none. */
export function groupChanges(before: Group | undefined, after: Group | undefined): GroupChange[] {
  const fields: readonly (readonly [string, (group: Group) => string])[] = [
    ["Moderation", (group) => (group.moderated ? "moderated" : "unmoderated")],
    ["Mail to the moderator", (group) => group.submission ?? ""],
    ["Description", (group) => visible(group.description ?? "")],
  ];
  return fields.map(([field, of]) => ({ field, before: before ? of(before) : "", after: after ? of(after) : "" }))
    .filter((each) => each.before !== each.after);
}

/** Whether approving works for it here. A checkgroups has a page for its changes. */
export function canApprove({ effect }: ControlMessage): boolean {
  return effect !== undefined && effect.kind !== "refused";
}

/** A value for a command line. A Message-ID may have quotes and dollar signs in it. */
export function shellQuoted(value: string): string {
  return `'${value.replaceAll("'", "'\\''")}'`;
}

export type Decision = "approve" | "ignore";

export interface DecisionResult {
  readonly message_id: string;
  /** `done`, or why not. */
  readonly result: string;
  readonly text?: string;
  readonly present?: Marked<ControlMessage>;
}

export interface Outcome {
  readonly decision: Decision;
  readonly results: readonly { readonly message: Waiting; readonly done: boolean; readonly text: string; readonly present: Marked<ControlMessage> | undefined }[];
}

/** So many go in one request, so that it ends in time and others get their turn. gonn takes 100. */
export const atOnce = 25;

/** Decides on messages by the state that the page showed of each. Each has a result, and one that fails does not stop the others. */
export async function decide(app: App, decision: Decision, messages: readonly Waiting[]): Promise<Outcome> {
  const results: Outcome["results"][number][] = [];
  let failure = "";
  for (let at = 0; at < messages.length; at += atOnce) {
    const batch = messages.slice(at, at + atOnce);
    if (failure) {
      results.push(...batch.map((message) => ({ message, done: false, text: "Nothing was done, since the one before failed.", present: undefined })));
      continue;
    }
    try {
      const answer = await app.change<{ results: readonly DecisionResult[] }>("POST", `/control-messages/${decision}`,
        { messages: batch.map(({ mark, state }) => ({ message_id: state.message_id, mark })) });
      results.push(...batch.map((message, index) => {
        const result = answer.results[index];
        return { message, done: result?.result === "done", text: result ? resultText(result) : "", present: result?.present };
      }));
    } catch (error) {
      failure = errorText(error) || (error instanceof ApiError ? error.message : "");
      results.push(...batch.map((message) => ({ message, done: false, text: failure, present: undefined })));
    }
  }
  return { decision, results };
}

export const goneText = "It no longer waits. Somebody else decided on it, a newer message took its place, or its group was changed so that it had no point any more. Nothing was done.";

function resultText({ result, text = "", present }: DecisionResult): string {
  if (result !== "changed") {
    return text;
  }
  return present?.state ? `Something else changed first, so nothing was done. Now approving it means: ${effectText(present.state)}.` : goneText;
}
