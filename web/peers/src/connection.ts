// The way of the app to the peers' interface: a login that goes with each request, and
// the words for what can go wrong.

/** Sends a request for a call of the interface, such as "subscription", with the login. */
export type Send = (call: string, init?: RequestInit) => Promise<Response>;

export class RequestError extends Error {
  constructor(readonly status: number, message: string) {
    super(message);
  }
}

// A login can wait 30 s because of failed ones before it, and then 20 s for a
// free slot, with the server's default settings. This is longer than both.
const patience = 60_000;

/** Returns what sends requests for a peer. It asks nothing yet. */
export function connect(peer: string, username: string, password: string, request: typeof fetch = fetch): Send {
  if (!/^[a-z0-9][a-z0-9._-]{0,127}$/.test(peer)) {
    throw new RequestError(400, "Enter a valid peer name.");
  }
  const base = `/peers/api/v1/${encodeURIComponent(peer)}/`;
  const authorization = basicAuthorization(username, password);
  return async (call, init) => {
    const headers = new Headers(init?.headers);
    headers.set("Authorization", authorization);
    headers.set("Accept", "application/json");
    const tooLong = AbortSignal.timeout(patience);
    return request(base + call, {
      ...init,
      headers,
      credentials: "omit",
      redirect: "error",
      cache: "no-store",
      signal: init?.signal ? AbortSignal.any([init.signal, tooLong]) : tooLong,
    });
  };
}

function basicAuthorization(username: string, password: string): string {
  let octets = "";
  for (const byte of new TextEncoder().encode(`${username}:${password}`)) {
    octets += String.fromCharCode(byte);
  }
  return `Basic ${btoa(octets)}`;
}

/** The error for an answer without success. `failed` is the text if the status says nothing more. */
export async function responseError(response: Response, failed: string): Promise<RequestError> {
  const { status } = response;
  switch (status) {
    case 401:
      return new RequestError(status, "The username or password was rejected.");
    case 403:
      return new RequestError(status, "This login cannot access that peer.");
    case 400: {
      const details = (await response.text()).trim().slice(0, 360);
      return new RequestError(status, details || "Check the requested group patterns.");
    }
    case 413:
      return new RequestError(status, "The requested patterns are too long.");
    case 429:
      return new RequestError(
        status,
        `Too many failed logins from your address. It is locked out for ${longestWait(response)}. Check the login before you try again.`,
      );
    case 503:
      return new RequestError(status, "The server is busy. Try again in a moment.");
    default:
      return new RequestError(status, failed);
  }
}

// longestWait says in words what Retry-After gives in seconds.
function longestWait(response: Response): string {
  const after = response.headers.get("Retry-After") ?? "";
  if (!/^[0-9]{1,9}$/.test(after)) {
    return "a while";
  }
  const seconds = Number(after);
  if (seconds > 60) {
    return `at most ${Math.ceil(seconds / 60)} minutes`;
  }
  return `at most ${seconds} ${seconds === 1 ? "second" : "seconds"}`;
}

// errorMessage is the text to show for anything that a request throws.
export function errorMessage(error: unknown): string {
  if (error instanceof RequestError) {
    return error.message;
  }
  if (error instanceof DOMException && error.name === "TimeoutError") {
    return "The server did not answer in time. Try again in a minute.";
  }
  return "Could not reach the subscription service. Check the connection and try again.";
}

// withNotice returns what work does, and calls notice if that takes long.
export async function withNotice<T>(work: Promise<T>, notice: () => void): Promise<T> {
  const timer = setTimeout(notice, 3_000);
  try {
    return await work;
  } finally {
    clearTimeout(timer);
  }
}
