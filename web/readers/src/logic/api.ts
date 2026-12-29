// The client of gonn's interface for readers, docs/reference/reader-api.md.
// Types name only what the app uses; unknown fields are ignored.

import type { SearchOptions } from "./query";

export type Posting = "open" | "moderated" | "closed";

/** The name and the address that others see. */
export interface Identity {
  readonly name: string;
  readonly address: string;
}

export interface Session {
  readonly username: string;
  readonly postIdentity: Identity | null;
  readonly motd: string | null;
}

export interface Group {
  readonly name: string;
  readonly description: string;
  readonly posting: Posting;
  readonly unread: number;
}

export interface GroupList {
  readonly version: string;
  readonly groups: readonly Group[];
}

export interface KnownGroup {
  readonly name: string;
  readonly description: string;
  readonly posting: Posting;
  readonly subscribed: boolean;
}

export interface Subscriptions {
  readonly version: string;
  readonly groups: readonly string[];
}

export type ArticleState = "unread" | "selected" | "later" | "read";

/** The numbers from the first to the second, both included. */
export type Range = readonly [number, number];

export interface Why {
  readonly rule?: number;
  readonly answersOwn?: boolean;
}

export interface MenuArticle {
  readonly number: number;
  readonly from: string;
  readonly date: string;
  readonly lines: number;
  readonly depth: number;
  readonly state: ArticleState;
  readonly why?: Why;
  readonly hidden?: boolean;
}

export interface MenuThread {
  readonly root: string;
  readonly subject: string;
  readonly startMissing?: boolean;
  readonly older?: number;
  readonly why?: Why;
  readonly articles: readonly MenuArticle[];
}

export interface Menu {
  readonly group: string;
  readonly through: number;
  readonly olderUnread: number;
  readonly hidden: number;
  readonly hiddenArticles: readonly Range[];
  readonly threads: readonly MenuThread[];
}

export interface RuleRequest {
  readonly effect: "select" | "hide";
  readonly field: "thread" | "subject" | "author";
  readonly value: string;
  /** A pattern, such as `comp.lang.*`. */
  readonly groups: string;
  readonly expires: string | null;
}

export interface Rule extends RuleRequest {
  readonly id: number;
}

export interface MenuOptions {
  /** Read articles too. */
  readonly all?: boolean;
  /** What rules hide is there too. */
  readonly hidden?: boolean;
}

export interface LaterArticle {
  readonly group: string;
  readonly number: number;
  readonly subject: string;
  readonly from: string;
  readonly date: string;
}

export interface LaterList {
  /** The newest mark first. */
  readonly articles: readonly LaterArticle[];
  /** Whether more are kept than the list holds. */
  readonly more: boolean;
}

export interface GroupNumber {
  readonly group: string;
  readonly number: number;
}

export interface Header {
  readonly name: string;
  readonly value: string;
  readonly bidi?: boolean;
}

export interface Part {
  readonly kind: "text" | "quote" | "signature" | "attachment" | "article";
  readonly level?: number;
  readonly text?: string;
  readonly number?: number;
  readonly name?: string;
  readonly type?: string;
  readonly size?: number;
  readonly headers?: readonly Header[];
  readonly parts?: readonly Part[];
  readonly bidi?: boolean;
  readonly signed?: boolean;
  readonly unknownCharset?: string;
}

export interface Article {
  readonly messageId: string;
  readonly groups: readonly GroupNumber[];
  readonly answers: { readonly messageId: string; readonly groups: readonly GroupNumber[] } | null;
  readonly headers: readonly Header[];
  readonly parts: readonly Part[];
  readonly cut?: readonly string[];
  /** Whether the reader posted it here and can take it back. */
  readonly canCancel?: boolean;
}

export interface PostRequest {
  /** The same for each attempt. */
  readonly key: string;
  readonly answers?: string;
  readonly groups: readonly string[];
  readonly subject: string;
  readonly text: string;
}

export interface Posted {
  readonly messageId: string;
  /** `mailed` to the moderator of a group. */
  readonly result: "filed" | "mailed";
}

export interface MarksRequest {
  readonly group: string;
  readonly read?: readonly (number | Range)[];
  readonly unread?: readonly (number | Range)[];
  readonly selected?: readonly (number | Range)[];
  readonly later?: readonly (number | Range)[];
}

export interface MarksAnswer {
  readonly groups: readonly { readonly name: string; readonly unread: number }[];
}

/** What a search and a whole thread tell of an article. It is opened and marked in `group`. */
export interface FoundArticle extends GroupNumber {
  readonly messageId: string;
  readonly from: string;
  readonly date: string;
  readonly lines: number;
  readonly state: ArticleState;
}

export interface Hit extends FoundArticle {
  readonly subject: string;
  /** All its groups. */
  readonly groups: readonly GroupNumber[];
}

export interface SearchAnswer {
  /** The newest first. */
  readonly hits: readonly Hit[];
  /** The option `page` for the next page, or null after the last one. A page before it can be empty. */
  readonly next: string | null;
  /** The only group that was searched, since gonn has no list of all articles now. */
  readonly onlyGroup?: string;
}

export interface ThreadArticle extends FoundArticle {
  readonly depth: number;
}

export interface Thread {
  readonly root: string;
  readonly subject: string;
  readonly startMissing?: boolean;
  readonly articles: readonly ThreadArticle[];
}

export interface ThreadAnswer {
  readonly thread: Thread;
  /** Whether the thread has more articles than the answer. */
  readonly more: boolean;
  readonly onlyGroup?: string;
}

export type Settings = Readonly<Record<string, unknown>>;

/** An error of gonn, status 0 with the code `offline` without an answer, or 499 with `replaced` for a request that the app gave up. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    text: string,
    /** Seconds, from Retry-After. */
    readonly retryAfter = 0,
    /** The present list, with the code `changed`. */
    readonly present?: Subscriptions,
  ) {
    super(text);
  }

  get offline(): boolean {
    return this.status === 0;
  }

  /** Whether the same request can work a little later. */
  get passing(): boolean {
    return this.offline || this.status >= 500 || this.code === "too_many_requests";
  }
}

export interface Api {
  login(username: string, password: string): Promise<Session>;
  session(): Promise<Session>;
  logout(): Promise<void>;
  groups(): Promise<GroupList>;
  allGroups(): Promise<readonly KnownGroup[]>;
  subscribe(list: Subscriptions): Promise<Subscriptions>;
  menu(group: string, options?: MenuOptions): Promise<Menu>;
  article(group: string, number: number, charset?: string): Promise<Article>;
  articleById(messageId: string, charset?: string): Promise<Article>;
  search(options: SearchOptions, signal?: AbortSignal): Promise<SearchAnswer>;
  /** The whole thread of an article, read parts included, over all groups. */
  thread(group: string, number: number, signal?: AbortSignal): Promise<ThreadAnswer>;
  /** `closing` sends it in a way that outlives the page. */
  marks(marks: MarksRequest, closing?: boolean): Promise<MarksAnswer>;
  /** What is kept for later in all groups. */
  later(): Promise<LaterList>;
  rules(): Promise<readonly Rule[]>;
  /** A rule that differs only in its end from one that is there changes that one. */
  addRule(rule: RuleRequest): Promise<Rule>;
  changeRule(id: number, rule: RuleRequest): Promise<Rule>;
  deleteRule(id: number): Promise<void>;
  post(post: PostRequest): Promise<Posted>;
  cancel(messageId: string): Promise<void>;
  settings(): Promise<Settings>;
  saveSettings(changes: Settings): Promise<void>;
}

export interface ApiOptions {
  readonly fetch?: typeof fetch;
}

const base = "/readers/api/v1";
const timeout = 30_000;

export function articlePath(group: string, number: number): string {
  return `${base}/groups/${encodeURIComponent(group)}/articles/${number}`;
}

export function sourcePath(group: string, number: number): string {
  return `${articlePath(group, number)}/source`;
}

export function partPath(group: string, number: number, part: number, inline = false): string {
  return `${articlePath(group, number)}/parts/${part}${inline ? "?inline=1" : ""}`;
}

export function createApi(options: ApiOptions = {}): Api {
  const request = options.fetch ?? ((input, init) => fetch(input, init));

  async function call(method: string, path: string, body?: unknown, closing = false, given?: AbortSignal): Promise<unknown> {
    let response: Response;
    let text: string;
    try {
      response = await request(base + path, {
        method,
        headers: body === undefined ? {} : { "Content-Type": "application/json" },
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
        credentials: "same-origin",
        redirect: "error",
        ...(closing ? { keepalive: true } : { signal: AbortSignal.any([AbortSignal.timeout(timeout), ...(given ? [given] : [])]) }),
      });
      text = await response.text();
    } catch {
      if (given?.aborted) {
        throw new ApiError(499, "replaced", "The request was replaced by another one.");
      }
      throw new ApiError(0, "offline", "No connection to the server.");
    }
    if (response.ok) {
      return text === "" ? undefined : parsed(text, response.status);
    }
    throw errorOf(response, text);
  }

  const query = (charset?: string) => (charset ? `?charset=${encodeURIComponent(charset)}` : "");
  return {
    login: async (username, password) => (await call("POST", "/session", { username, password })) as Session,
    session: async () => (await call("GET", "/session")) as Session,
    logout: async () => void (await call("DELETE", "/session")),
    groups: async () => (await call("GET", "/groups")) as GroupList,
    allGroups: async () => ((await call("GET", "/groups?all=1")) as { groups: KnownGroup[] }).groups,
    subscribe: async (list) => (await call("PUT", "/subscriptions", list)) as Subscriptions,
    menu: async (group, { all = false, hidden = false } = {}) => {
      const query = [all && "all=1", hidden && "show=hidden"].filter(Boolean).join("&");
      return (await call("GET", `/groups/${encodeURIComponent(group)}/menu${query && `?${query}`}`)) as Menu;
    },
    article: async (group, number, charset) =>
      (await call("GET", articlePath(group, number).slice(base.length) + query(charset))) as Article,
    articleById: async (id, charset) =>
      (await call("GET", `/articles/${encodeURIComponent(id)}${query(charset)}`)) as Article,
    // Each value is escaped, so the plus sign of a time zone is %2B.
    search: async (options, signal) =>
      (await call("GET", `/search?${Object.entries(options).map(([name, value]) => `${name}=${encodeURIComponent(value)}`).join("&")}`, undefined, false, signal)) as SearchAnswer,
    thread: async (group, number, signal) =>
      (await call("GET", `${articlePath(group, number).slice(base.length)}/thread`, undefined, false, signal)) as ThreadAnswer,
    marks: async (marks, closing) => (await call("POST", "/marks", marks, closing)) as MarksAnswer,
    later: async () => (await call("GET", "/later")) as LaterList,
    rules: async () => ((await call("GET", "/rules")) as { rules: Rule[] }).rules,
    addRule: async (rule) => (await call("POST", "/rules", rule)) as Rule,
    changeRule: async (id, rule) => (await call("PUT", `/rules/${id}`, rule)) as Rule,
    deleteRule: async (id) => void (await call("DELETE", `/rules/${id}`)),
    post: async (post) => (await call("POST", "/articles", post)) as Posted,
    cancel: async (messageId) => void (await call("POST", "/articles/cancel", { messageId })),
    settings: async () => (await call("GET", "/settings")) as Settings,
    saveSettings: async (changes) => void (await call("PUT", "/settings", changes)),
  };
}

function parsed(text: string, status: number): unknown {
  try {
    return JSON.parse(text);
  } catch {
    // Such as a page of a proxy or of a hotel's network.
    throw new ApiError(status >= 500 ? status : 502, "no_json", "The answer did not come from the news server.");
  }
}

function errorOf(response: Response, text: string): ApiError {
  let body: { error?: { code?: unknown; text?: unknown }; present?: Subscriptions } | undefined;
  try {
    body = JSON.parse(text);
  } catch {
    // Handled below.
  }
  const seconds = Number(response.headers.get("Retry-After"));
  return new ApiError(
    response.status,
    typeof body?.error?.code === "string" ? body.error.code : "unknown",
    typeof body?.error?.text === "string" ? body.error.text : `The server answered with status ${response.status}.`,
    Number.isFinite(seconds) && seconds > 0 ? seconds : 0,
    body?.present,
  );
}
