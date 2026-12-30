// The way of the apps to gonn's JSON interfaces: one request, one answer or ApiError.

/** An error of gonn, status 0 with the code `offline` without an answer, or 499 with `replaced` for a request that the app gave up. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    text: string,
    /** Seconds, from Retry-After. */
    readonly retryAfter = 0,
    /** What there is now, with the code `changed`. */
    readonly present?: unknown,
    /** The line that is wrong in the text that was sent, from 1. */
    readonly line?: number,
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

export type Fetch = typeof fetch;

export interface CallerOptions {
  /** The path before that of each call. */
  readonly base: string;
  /** What the app calls gonn, for the text when somebody else answers. */
  readonly server: string;
  /** Sent with each request. */
  readonly headers?: Readonly<Record<string, string>>;
  readonly fetch?: Fetch;
}

export interface Sending {
  /** Sent as JSON. */
  readonly body?: unknown;
  readonly headers?: Readonly<Record<string, string>>;
  /** Milliseconds until the app gives up, 30 seconds by default. */
  readonly timeout?: number;
  readonly signal?: AbortSignal | undefined;
  /** The request outlives the page, and has no timeout. */
  readonly keepalive?: boolean;
}

/**
 * How long to wait for the answer to a login, in milliseconds. It can wait 30 s because of
 * failed ones before it, also of strangers who guess, and then 20 s for a free slot, with
 * gonn's default settings. This is longer than both. Whoever gives up earlier lets
 * strangers keep people out.
 */
export const loginPatience = 60_000;

export type Caller = (method: string, path: string, sending?: Sending) => Promise<unknown>;

export function createCaller({ base, server, headers = {}, fetch: request = (input, init) => fetch(input, init) }: CallerOptions): Caller {
  return async (method, path, { body, headers: more, timeout = 30_000, signal, keepalive } = {}) => {
    let response: Response;
    let text: string;
    try {
      response = await request(base + path, {
        method,
        headers: { ...headers, ...more, ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
        credentials: "same-origin",
        redirect: "error",
        ...(keepalive ? { keepalive } : { signal: AbortSignal.any([AbortSignal.timeout(timeout), ...(signal ? [signal] : [])]) }),
      });
      text = await response.text();
    } catch {
      if (signal?.aborted) {
        throw new ApiError(499, "replaced", "The request was replaced by another one.");
      }
      throw new ApiError(0, "offline", "No connection to the server.");
    }
    if (!response.ok) {
      throw errorOf(response, text);
    }
    if (text === "") {
      return undefined;
    }
    try {
      return JSON.parse(text) as unknown;
    } catch {
      // Such as a page of a proxy or of a hotel's network.
      throw new ApiError(502, "no_json", `The answer did not come from ${server}.`);
    }
  };
}

function errorOf(response: Response, text: string): ApiError {
  let body: { error?: { code?: unknown; text?: unknown }; present?: unknown; line?: unknown } | undefined;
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
    typeof body?.line === "number" ? body.line : undefined,
  );
}
