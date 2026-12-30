// The accounts of readers. gonn's side is internal/adminapi/readers.go.

/** The most posts in an hour. 0 is no limit. */
export interface PostLimits {
  readonly posts_per_hour?: number;
  readonly moderated_posts_per_hour?: number;
}

/** A limit that is not there is that of the site. */
export interface Reader extends PostLimits {
  readonly username: string;
  readonly enabled: boolean;
  readonly groups: string;
  readonly moderates: string;
}

export interface ReaderState extends Reader {
  readonly site_limits: Required<PostLimits>;
}

/** The answer of GET /reader-accounts. */
export interface ReadersFound {
  readonly readers: readonly Reader[];
  /** How many come before these. */
  readonly offset: number;
  readonly at_once: number;
  /** How many match the filter. */
  readonly found: number;
  readonly all: number;
  readonly site_limits: Required<PostLimits>;
}

/** The path of the calls for an account. */
export const pathOf = (name: string) => `/reader-accounts/${encodeURIComponent(name)}`;

/** What is wrong with a name, or "". These are the rules of gonn, and one of browsers: they take . and .. out of an address. internal/password/testdata/usernames.json is for both. */
export function nameProblem(name: string): string {
  if (name === "") {
    return "The account needs a name.";
  }
  if (name === "." || name === "..") {
    return "This name cannot be part of an address, so only the command could change the account.";
  }
  return /^[!-9;-~]{1,255}$/.test(name) ? "" : "Up to 255 letters, digits and signs of ASCII, without spaces and colons.";
}

/** The site's limits in words. */
export function siteLimitsText({ posts_per_hour: posts, moderated_posts_per_hour: moderated }: Required<PostLimits>): string {
  const count = (limit: number) => (limit === 0 ? "any number of" : `at most ${limit.toLocaleString("en")}`);
  return `${count(posts)} posts an hour, and ${count(moderated)} to moderators`;
}

/** The limits that an account has of its own, or "". */
export function ownLimitsText({ posts_per_hour: posts, moderated_posts_per_hour: moderated }: PostLimits): string {
  const count = (limit: number) => (limit === 0 ? "no limit" : limit.toLocaleString("en"));
  return [posts !== undefined && `posts: ${count(posts)}`, moderated !== undefined && `to moderators: ${count(moderated)}`].filter(Boolean).join(", ");
}

/** What is wrong with a limit as it was typed, or "". */
export const limitProblem = (text: string) => (/^\d{0,9}$/.test(text.trim()) ? "" : "A whole number, or nothing for the limit of the site.");

/** A limit for gonn: "" leaves it as it is, and "site" goes back to that of the site. */
export function limitToSend(text: string, present: number | undefined): string {
  const typed = text.trim();
  const same = typed === "" ? present === undefined : Number(typed) === present;
  return same ? "" : typed === "" ? "site" : String(Number(typed));
}

// What is lost, in the words of the command and of the handbook. A test compares them.

/** From the question of `gonn reader remove`. */
export const removed = "its post ownership (a new account of that name cannot cancel or supersede its posts), and its web reader data";
/** From chapter 10. */
export const sessionsEnd = "Open sessions end at their next command";
