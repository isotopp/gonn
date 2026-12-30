import { RequestError, responseError, type Send } from "./connection";

const call = "subscription";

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

export async function openSubscription(send: Send): Promise<SubscriptionEditor> {
  let current = await readDocument(await send(call));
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
      const response = await send(call, {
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
      current = await readDocument(await send(call));
      conflict = false;
    },
  };
}

async function readDocument(response: Response): Promise<VersionedSubscription> {
  if (response.status !== 200) {
    throw await responseError(response, "The server could not process the subscription.");
  }
  const etag = response.headers.get("ETag");
  const view: unknown = await response.json();
  if (etag === null || !/^"[^"\s]+"$/.test(etag) || !isSubscriptionView(view)) {
    throw new RequestError(0, "The server returned an invalid subscription.");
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
