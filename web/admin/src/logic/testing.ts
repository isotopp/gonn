// A gonn for the tests: it answers with the examples of internal/adminapi, and notes
// what it was asked. A test sets the answers of its own calls.

import { vi } from "vitest";
import errors from "../../../../internal/adminapi/examples/errors.json";
import readOnlySession from "../../../../internal/adminapi/examples/session-read-only.json";
import session from "../../../../internal/adminapi/examples/session.json";
import site from "../../../../internal/adminapi/examples/site.json";
import { ApiError, type Caller, type Session } from "./api";
import { App } from "./app";

export const full = session as Session;
export const readOnly = readOnlySession as Session;
export { site };

/** An error as gonn sends it. */
export function refusal(code: string): ApiError {
  const { status, error, present } = errors.find(({ error }) => error.code === code)!;
  return new ApiError(status, code, error.text, 0, present);
}

export const offline = () => new ApiError(0, "offline", "No connection to the server.");

/** An answer, an error to throw, or what makes one from the body, the path and the headers. */
export type Answer = unknown;

/** All that has been asked for is there: the answers of the fake come without a delay. */
export async function settled(): Promise<void> {
  for (let turn = 0; turn < 20; turn++) {
    await Promise.resolve();
  }
}

/**
 * The app with a gonn that has these answers, by method and path without the query.
 * `answers` can be changed later. `asked` has the requests since it was emptied, with an
 * "r" in front of those that the page made by itself. The frame asks for the jobs on
 * every page, which is only noted if the test has an answer for that.
 */
export function testApp(own: Record<string, Answer> = {}, hash = "") {
  const answers: Record<string, Answer> = { "GET /session": full, "GET /site": site, "DELETE /session": undefined, "GET /jobs": { jobs: [] }, ...own };
  const asked: string[] = [];
  const bodies: unknown[] = [];
  /** The last one of each call. */
  const timeouts: Record<string, number | undefined> = {};
  const api: Caller = async (method, path, { body, headers, signal, timeout } = {}) => {
    if (path !== "/jobs" || "GET /jobs" in own) {
      asked.push(`${headers?.["Gonn-Refresh"] ? "r " : ""}${method} ${path}`);
      bodies.push(body);
    }
    const name = `${method} ${path.split("?")[0]}`;
    timeouts[name] = timeout;
    if (!(name in answers)) {
      throw refusal("not_found");
    }
    const found = answers[name];
    const answer = await (typeof found === "function" ? found(body, path, headers ?? {}) : found);
    if (signal?.aborted) {
      throw new ApiError(499, "replaced", "");
    }
    if (answer instanceof ApiError) {
      throw answer;
    }
    return answer;
  };
  const address = {
    hash,
    entries: [] as string[],
    read: () => address.hash,
    write: (next: string) => {
      address.entries.push(address.hash);
      address.hash = next;
    },
    replace: (next: string) => void (address.hash = next),
  };
  const reload = vi.fn();
  const app = new App({ api, address, reload });
  return { app, answers, asked, bodies, timeouts, address, reload };
}
