import type { ComponentChildren } from "preact";
import type { App } from "../logic/app";
import { addressOf, type Params } from "../logic/place";

/** A link to the hits with these filters, or only its text for an account that may not see them. */
export function HitsLink({ app, query, children }: { app: App; query: Params; children: ComponentChildren }) {
  return app.state.session?.access === "full" ? <a class="link" href={addressOf("/spam/hits", {}, query)}>{children}</a> : <>{children}</>;
}
