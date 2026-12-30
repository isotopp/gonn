import { useLayoutEffect, useState } from "preact/hooks";

/** Something that keeps a state and tells when it changes. `subscribe` returns what ends it. */
export interface Stateful<S> {
  readonly state: S;
  subscribe(listener: () => void): () => void;
}

/** The state of it; the view is drawn again when it changes. */
export function useApp<S>(app: Stateful<S>): S {
  const [, draw] = useState({});
  // Before the first answer can arrive, so that no change is missed.
  useLayoutEffect(() => app.subscribe(() => draw({})), [app]);
  return app.state;
}
