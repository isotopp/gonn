// What the pages for groups get from gonn (internal/adminapi/groups.go) and send there.

/** An entry of the catalogue. Without a description or a submission form, gonn leaves them out. */
export interface GroupState {
  readonly name: string;
  readonly moderated: boolean;
  readonly submission?: "wrapped" | "plain";
  readonly description?: string;
}

/** The answer of GET /groups: a part of the groups that the filter finds. */
export interface FoundGroups {
  readonly groups: readonly GroupState[];
  /** All groups here, those that the filter finds, and those of them that come before this part. */
  readonly carried: number;
  readonly found: number;
  readonly before: number;
}

/** The answer of GET /groups/{group}/uses, apart from the entry of the catalogue. */
export interface GroupUses {
  readonly storage: { readonly rule: string; readonly to: string };
  readonly moderator: { readonly address?: string; readonly problem?: string } | null;
  readonly peers: readonly { readonly name: string; readonly paused: boolean }[];
}

/** The moderation and the submission form in one, as the forms offer them. */
export type Moderation = "unmoderated" | "wrapped" | "plain";

export function moderationOf({ moderated, submission }: GroupState): Moderation {
  return moderated ? submission ?? "wrapped" : "unmoderated";
}

/** What gonn takes for it. */
export function moderationBody(moderation: Moderation): { moderated: boolean; submission?: string } {
  return moderation === "unmoderated" ? { moderated: false } : { moderated: true, submission: moderation };
}

/** The path of the calls for a group. */
export const groupPath = (name: string) => `/groups/${encodeURIComponent(name)}`;

/** gonn checks a name as well. This is for the words beside the field, and for a name that no address can have, such as "..". internal/groups/testdata/names.json is for both. */
export function wrongName(name: string): string | undefined {
  return /^[a-z0-9+_-]+(\.[a-z0-9+_-]+)*$/i.test(name) ? undefined
    : "A group name has parts of letters, digits, +, - and _, with a dot between two parts.";
}

/** What removing a group does, in the words of gonn (removalText in internal/admission/group_find.go). A test compares them. */
export const removalText = `New articles in the group go to the group junk or are rejected, unless they are also in another carried group.
Readers no longer see the group or its articles.
Articles that are stored stay until they are overwritten or expire. If you carry the group again before then, readers see them again.
`;
