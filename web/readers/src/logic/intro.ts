// Three short steps on the first real menu: select, go on, take back. They
// go on with what the reader does. Nothing of them marks an article.

import type { App } from "./app";

export interface Intro {
  readonly step: 0 | 1 | 2;
  /** The group of the last step. In another one, the reader knows enough. */
  readonly group?: string | undefined;
}

/** What the reader has just done may be the step that he sees. */
export function next({ state, screen }: App): Intro | "done" | undefined {
  const { intro, visit } = state;
  if (!intro || !visit) {
    return undefined;
  }
  switch (intro.step) {
    case 0:
      return visit.chosen.size > 0 || visit.starts.length > 1 ? { step: 1 } : undefined;
    case 1:
      return screen === "article" && visit.reading ? { step: 2, group: visit.menu.group } : undefined;
    case 2:
      return intro.group !== undefined && visit.menu.group !== intro.group ? "done" : undefined;
  }
}
