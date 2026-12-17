import { useLayoutEffect, useState } from "preact/hooks";
import type { App, State } from "../logic/app";

/** The app's state; the view is drawn again when it changes. */
export function useApp(app: App): State {
  const [, draw] = useState({});
  // Before the first answer can arrive, so that no change is missed.
  useLayoutEffect(() => app.subscribe(() => draw({})), [app]);
  return app.state;
}
