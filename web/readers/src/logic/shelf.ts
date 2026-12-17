// The articles that were loaded, so that none is fetched twice.

import { ApiError, type Api, type Article } from "./api";

export type ArticleRef =
  | { readonly group: string; readonly number: number; readonly charset?: string }
  | { readonly messageId: string; readonly charset?: string };

export type Slot =
  | { readonly status: "loading" }
  | { readonly status: "ready"; readonly article: Article }
  | { readonly status: "gone" }
  | { readonly status: "failed"; readonly error: ApiError };

export function refKey(ref: ArticleRef): string {
  return `${"messageId" in ref ? ref.messageId : `${ref.group}/${ref.number}`}?${ref.charset ?? ""}`;
}

const capacity = 300;

export class Shelf {
  private readonly slots = new Map<string, Slot>();
  private readonly coming = new Map<string, Promise<Slot>>();

  constructor(
    private readonly api: Pick<Api, "article" | "articleById">,
    /** Called after each change, with the error if there was one. */
    private readonly changed: (error?: ApiError) => void,
  ) {}

  get(ref: ArticleRef): Slot | undefined {
    return this.slots.get(refKey(ref));
  }

  /** Fetches an article, unless it is here or on its way. */
  load(ref: ArticleRef): Promise<Slot> {
    const key = refKey(ref);
    const present = this.slots.get(key);
    if (present && (present.status === "ready" || present.status === "gone")) {
      return Promise.resolve(present);
    }
    const coming = this.coming.get(key) ?? this.fetch(key, ref);
    this.coming.set(key, coming);
    return coming;
  }

  private async fetch(key: string, ref: ArticleRef): Promise<Slot> {
    this.slots.set(key, { status: "loading" });
    let slot: Slot;
    try {
      const article = "messageId" in ref
        ? await this.api.articleById(ref.messageId, ref.charset)
        : await this.api.article(ref.group, ref.number, ref.charset);
      slot = { status: "ready", article };
    } catch (error) {
      if (!(error instanceof ApiError)) {
        throw error;
      }
      slot = error.code === "not_found" ? { status: "gone" } : { status: "failed", error };
    }
    this.coming.delete(key);
    this.slots.delete(key); // The newest last.
    this.slots.set(key, slot);
    for (const [oldest, { status }] of this.slots) {
      if (this.slots.size <= capacity) {
        break;
      }
      if (status !== "loading") {
        this.slots.delete(oldest);
      }
    }
    this.changed(slot.status === "failed" ? slot.error : undefined);
    return slot;
  }

  /** The article was cancelled. */
  forget(messageId: string): void {
    for (const [key, slot] of this.slots) {
      if (slot.status === "ready" && slot.article.messageId === messageId) {
        this.slots.delete(key);
      }
    }
  }

  /** What failed can be loaded ahead again. */
  forgetFailed(): void {
    for (const [key, { status }] of this.slots) {
      if (status === "failed") {
        this.slots.delete(key);
      }
    }
  }
}
