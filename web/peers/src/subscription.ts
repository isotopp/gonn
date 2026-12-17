export interface SubscriptionView {
  readonly allowed: string;
  readonly requested: string;
  readonly effective: { readonly allowed: string; readonly requested: string };
  readonly effectiveGroups: readonly string[];
}

export interface SubscriptionEditor {
  readonly view: SubscriptionView;
  readonly conflict: boolean;
  save(requested: string): Promise<"saved" | "conflict">;
  reload(): Promise<void>;
}

interface VersionedSubscription {
  view: SubscriptionView;
  etag: string;
}

export class SubscriptionError extends Error {
  constructor(readonly status: number, message: string) {
    super(message);
  }
}

// A login can wait 30 s because of failed ones before it, and then 20 s for a
// free slot, with the server's default settings. This is longer than both.
const patience = 60_000;

export async function openSubscription(
  peer: string,
  username: string,
  password: string,
  request: typeof fetch = fetch,
): Promise<SubscriptionEditor> {
  if (!/^[a-z0-9][a-z0-9._-]{0,127}$/.test(peer)) {
    throw new SubscriptionError(400, "Enter a valid peer name.");
  }

  const endpoint = `/peers/api/v1/${encodeURIComponent(peer)}/subscription`;
  const authorization = basicAuthorization(username, password);

  async function send(init?: RequestInit): Promise<Response> {
    const headers = new Headers(init?.headers);
    headers.set("Authorization", authorization);
    headers.set("Accept", "application/json");
    return request(endpoint, {
      ...init,
      headers,
      credentials: "omit",
      redirect: "error",
      cache: "no-store",
      signal: AbortSignal.timeout(patience),
    });
  }

  let current = await readDocument(await send());
  let conflict = false;
  return {
    get view() {
      return current.view;
    },
    get conflict() {
      return conflict;
    },
    async save(requested) {
      if (conflict) {
        return "conflict";
      }
      const response = await send({
        method: "PUT",
        headers: { "Content-Type": "application/json", "If-Match": current.etag },
        body: JSON.stringify({ requested }),
      });
      if (response.status === 412) {
        conflict = true;
        void response.body?.cancel().catch(() => undefined);
        return "conflict";
      }
      current = await readDocument(response);
      return "saved";
    },
    async reload() {
      current = await readDocument(await send());
      conflict = false;
    },
  };
}

function basicAuthorization(username: string, password: string): string {
  let octets = "";
  for (const byte of new TextEncoder().encode(`${username}:${password}`)) {
    octets += String.fromCharCode(byte);
  }
  return `Basic ${btoa(octets)}`;
}

async function readDocument(response: Response): Promise<VersionedSubscription> {
  if (response.status !== 200) {
    throw await responseError(response);
  }
  const etag = response.headers.get("ETag");
  const view: unknown = await response.json();
  if (etag === null || !/^"[^"\s]+"$/.test(etag) || !isSubscriptionView(view)) {
    throw new SubscriptionError(0, "The server returned an invalid subscription.");
  }
  return { view, etag };
}

function isSubscriptionView(value: unknown): value is SubscriptionView {
  return (
    typeof value === "object" && value !== null &&
    "allowed" in value && typeof value.allowed === "string" &&
    "requested" in value && typeof value.requested === "string" &&
    "effective" in value && typeof value.effective === "object" && value.effective !== null &&
    "allowed" in value.effective && typeof value.effective.allowed === "string" &&
    "requested" in value.effective && typeof value.effective.requested === "string" &&
    "effectiveGroups" in value && Array.isArray(value.effectiveGroups) &&
    value.effectiveGroups.every((name) => typeof name === "string")
  );
}

async function responseError(response: Response): Promise<SubscriptionError> {
  const { status } = response;
  switch (status) {
    case 401:
      return new SubscriptionError(status, "The username or password was rejected.");
    case 403:
      return new SubscriptionError(status, "This login cannot access that peer.");
    case 400: {
      const details = (await response.text()).trim().slice(0, 360);
      return new SubscriptionError(status, details || "Check the requested group patterns.");
    }
    case 413:
      return new SubscriptionError(status, "The requested patterns are too long.");
    case 429:
      return new SubscriptionError(
        status,
        `Too many failed logins from your address. It is locked out for ${longestWait(response)}. Check the login before you try again.`,
      );
    case 503:
      return new SubscriptionError(status, "The server is busy. Try again in a moment.");
    default:
      return new SubscriptionError(status, "The server could not process the subscription.");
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

// errorMessage is the text to show for anything that an editor throws.
export function errorMessage(error: unknown): string {
  if (error instanceof SubscriptionError) {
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
