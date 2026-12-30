// The way to gonn's calls for this app, below /admin/api. They are private to it, so
// their only description is internal/adminapi and the examples there.

import { ApiError, createCaller, type Caller, type Fetch } from "../../../shared/http";

export { ApiError, type Caller } from "../../../shared/http";

export type Access = "full" | "read-only";

export interface Session {
  readonly name: string;
  readonly access: Access;
}

/** The answer of GET /site. An address is empty if that listener is off. */
export interface Site {
  readonly name: string;
  readonly version: string;
  readonly uptime_seconds: number;
  readonly listeners: {
    readonly nntp_implicit_tls: string;
    readonly nntp_starttls: string;
    readonly management_https: string;
    readonly metrics_http: string;
  };
}

/** The query of a GET. What is undefined or empty is left out, and a list is sent as a field that comes more than once. */
export type Query = Readonly<Record<string, string | number | readonly string[] | undefined>>;

/** The name of a build, from the address of its script. It is Version.Build in web/embed.go. */
export function buildOf(script: string): string {
  return /([^/]+)\.js$/.exec(script)?.[1] ?? "";
}

/** Each request names the build, so that gonn can refuse a page of another version. */
export function createApi(build: string, fetch?: Fetch): Caller {
  return createCaller({ base: "/admin/api", server: "gonn", headers: { "Gonn-Build": build }, ...(fetch ? { fetch } : {}) });
}

/** On a GET that the page sends by itself. It does not keep the session alive. */
export const refreshHeader = { "Gonn-Refresh": "1" };

export function withQuery(path: string, query: Query = {}): string {
  const fields = new URLSearchParams();
  for (const [name, value] of Object.entries(query)) {
    for (const each of Array.isArray(value) ? value : [value]) {
      if (each !== undefined && each !== "") {
        fields.append(name, String(each));
      }
    }
  }
  return fields.size > 0 ? `${path}?${fields}` : path;
}

/** Whether gonn did not answer: nobody did, or something before it, such as a proxy. */
export function unreachable(error: unknown): boolean {
  return error instanceof ApiError && (error.offline || (error.status >= 500 && ["unknown", "no_json"].includes(error.code)));
}

/** What the frame deals with itself: the login, or the page for an old build. */
const handled = ["no_session", "no_accounts", "reload", "replaced"];

/** The text of an error for the user, or "" if the frame shows what to do. It has words of the daemon, so it must be shown as text. */
export function errorText(error: unknown): string {
  if (!(error instanceof ApiError)) {
    return "Something went wrong in this page. Load it again.";
  }
  if (handled.includes(error.code)) {
    return "";
  }
  if (error.status === 404 && error.code === "unknown") {
    return "There is no admin interface at this address. It may be switched off (web.admin).";
  }
  if (error.code === "locked_out" && error.retryAfter > 0) {
    const minutes = Math.ceil(error.retryAfter / 60);
    return `${error.message} That is in ${minutes === 1 ? "a minute" : `${minutes} minutes`}.`;
  }
  return error.message;
}
