// The menu of a row: what applies to a thread, an article or a group. A
// button on the row opens it, a right click, and a key.

import type { App } from "./app";
import { moveBy } from "./groups";
import { openLater, releaseLater } from "./later";
import { texts } from "./texts";
import { rowsOf, type Row } from "./visit";

export type Popup = { readonly kind: "row"; readonly at: number } | { readonly kind: "group"; readonly name: string } | { readonly kind: "later"; readonly at: number };

export interface PopupItem {
  readonly label: string;
  readonly run: () => void;
}

function rowOf(app: App, at: number): Row | undefined {
  return app.state.visit && rowsOf(app.state.visit)[at];
}

export function titleOf(app: App, popup: Popup): string {
  if (popup.kind === "group") {
    return popup.name;
  }
  if (popup.kind === "later") {
    return app.state.later?.articles[popup.at]?.subject ?? "";
  }
  const row = rowOf(app, popup.at);
  return !row ? "" : row.article === undefined ? row.source.subject : `${row.first.from}, ${row.source.subject}`;
}

export function itemsOf(app: App, popup: Popup): readonly PopupItem[] {
  if (popup.kind === "group") {
    const { name } = popup;
    const names = (app.state.groups?.groups ?? []).map((group) => group.name);
    return [
      ...([-1, 1] as const).filter((by) => moveBy(names, name, by)).map((by) => ({ label: by < 0 ? texts.up : texts.down, run: () => app.moveGroup(name, by) })),
      { label: texts.unsubscribe, run: () => app.unsubscribe(name) },
    ];
  }
  const { at } = popup;
  if (popup.kind === "later") {
    return [
      { label: texts.readHere, run: () => openLater(app, at) },
      { label: texts.keepNoLonger, run: () => releaseLater(app, at) },
      { label: texts.markRead, run: () => releaseLater(app, at, "read") },
    ];
  }
  const row = rowOf(app, at);
  if (!row) {
    return [];
  }
  const rule = app.state.rules?.find(({ id }) => id === row.why?.rule);
  const items = [
    { label: row.chosen === "all" ? texts.release : texts.select, run: () => app.toggleRow(at) },
    row.open !== undefined && { label: row.open ? texts.hideArticles : texts.showArticles(row.source.articles.length), run: () => app.openRow(at, !row.open) },
    { label: row.open === undefined ? texts.readHere : texts.readFirstHere, run: () => app.peekRow(at) },
    { label: row.read ? texts.markUnread : texts.markRead, run: () => app.markRow(at, row.read ? "unread" : "read") },
    { label: row.allLater ? texts.keepNoLonger : texts.keep, run: () => app.keepRow(at) },
    { label: texts.hideOrSelect, run: () => app.makeRuleOf(at) },
    ...(rule ? [{ label: texts.ruleAbout(app.ruleText(rule.id)), run: () => app.editRule(rule) }] : []),
  ];
  return items.filter((item) => item !== false);
}
