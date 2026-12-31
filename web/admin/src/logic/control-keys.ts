// The keys that sign group control messages, and what the page says about one.

import type { Marked } from "./app";

/** A key, as gonn group control key list has it. The names in it are what its maker wrote. */
export interface ControlKey {
  readonly fingerprint: string;
  readonly key_id: string;
  readonly type: string;
  readonly algorithm: string;
  readonly bits: number;
  readonly weak: boolean;
  readonly created: string;
  readonly user_ids: readonly string[];
  readonly pattern: string;
  readonly enabled: boolean;
}

/** An entry of GET /control-keys. The validity is beside the state, since it changes by itself. */
export interface ListedKey extends Marked<ControlKey> {
  readonly state: ControlKey;
  readonly validity?: "revoked" | "expired";
}

/** The answer of POST /control-keys/look: what an import would add. `shown` goes back with it. */
export interface KeyOffer {
  readonly key: ControlKey;
  readonly shown: string;
}

/** A new key that a refresh found. It is imported with `file`, the groups of `key`, and `shown`. */
export interface NewKey extends KeyOffer {
  readonly file: string;
}

/** What a refresh did with one key. `key` is as it is now. */
export interface Refreshed {
  readonly key: ControlKey & { readonly validity?: ListedKey["validity"] };
  readonly result: "unchanged" | "updated" | "not_found" | "may_be_revoked" | "failed" | "no_address";
  /** Where the key was looked for, or "". */
  readonly address: string;
  readonly reason: string;
  readonly new: readonly NewKey[];
}

/** The answer of the job that POST /control-keys/refresh starts. */
export interface Refresh {
  readonly keys: readonly Refreshed[];
}

export function resultOf({ result, key }: Refreshed): string {
  switch (result) {
    case "unchanged":
      return "Nothing new.";
    case "updated":
      return key.validity === "revoked" ? "Updated. The key is revoked, so messages signed with it no longer count." : "Updated.";
    case "not_found":
      return "It is not published there. The key stays as it was.";
    case "may_be_revoked":
      return "gonn cannot check a revocation in the published copy. The key stays as it was.";
    case "failed":
      return "That failed. The key stays as it was.";
    case "no_address":
      return "gonn does not know where it is published. The key stays as it was.";
  }
}

/** The part of GET /stats that says whether gonn can check signatures at all. */
export interface ControlChecks {
  readonly control_checks: { readonly ready: boolean; readonly reason: string };
}

/** The largest key file that gonn reads, in bytes. */
export const maxKeyBytes = 256 << 10;

/** What gonn does with a message that has a good signature by this key. */
export function effectOf({ enabled }: ControlKey, validity: ListedKey["validity"]): string {
  if (validity === "revoked") {
    return "It does not count, since the owner of the key has withdrawn it. gonn treats the message like a forged one.";
  }
  if (!enabled) {
    return "It changes nothing by itself. The message waits for you, if it could change your groups.";
  }
  return "It takes effect at once, without asking you: it adds, changes and removes the groups above. If the message is about other groups too, it waits for you.";
}

/** Why a key is not to be relied on, in the words of the handbook, or "". */
export function weaknessOf({ weak, algorithm, bits }: ControlKey): string {
  return weak
    ? `${algorithm} with ${bits} bits has been too weak for new signatures for many years. It stops the ordinary forger, who only writes a false sender, but not an attacker with much money or computing power.`
    : "";
}

/** Whether somebody can make another key with the same fingerprint, but of another size: the fingerprint is an MD5, as in PGP 2. */
export function hasOldFingerprint({ fingerprint }: ControlKey): boolean {
  return fingerprint.length === 32;
}

/** The day a key was made, and how long ago that is, such as "1996-05-18, 30 years ago". */
export function madeAt({ created }: ControlKey, now: number): string {
  const [day, today] = [created.slice(0, 10), new Date(now).toISOString().slice(0, 10)];
  if (day > today) {
    return `${day}, which is in the future`;
  }
  const years = Number(today.slice(0, 4)) - Number(day.slice(0, 4)) - (today.slice(5) < day.slice(5) ? 1 : 0);
  return `${day}, ${years === 0 ? "less than a year" : years === 1 ? "a year" : `${years} years`} ago`;
}

/** Bytes as gonn takes a key file. */
export function base64(bytes: Uint8Array): string {
  let text = "";
  for (const byte of bytes) {
    text += String.fromCharCode(byte);
  }
  return btoa(text);
}
