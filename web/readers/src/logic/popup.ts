// The menu of a row: what applies to a thread, an article or a group. A
// button on the row opens it, a right click, and a key. The article on the
// screen has such a menu too, for what has no button above it.

import type { Hit } from "./api";
import type { App } from "./app";
import { headerOf } from "./article";
import type { CommandId } from "./commands";
import { moveBy } from "./groups";
import { keyOf, openLater, releaseLater } from "./later";
import { ruleOfArticle } from "./rules";
import { keepRow, markRow, openRow, openThread, rowOf } from "./search";
import { texts } from "./texts";
import { find } from "./reading";
import { rowsOf, type Row } from "./visit";

/** What a menu is opened for: a row of the page or of the list, or a group. */
export type PopupAt = { readonly kind: "row"; readonly at: number } | { readonly kind: "group"; readonly name: string } | { readonly kind: "later"; readonly at: number } | HitPopup | ArticlePopup;

/** For a row of a search or of a whole thread. */
interface HitPopup {
  readonly kind: "hit";
  readonly key: string;
}

/** For the article on the screen. */
interface ArticlePopup {
  readonly kind: "article";
}

/** What it is about. The rows can change while it is open, so it does not go by their place. */
export type Popup = { readonly kind: "group"; readonly name: string } | { readonly kind: "later"; readonly key: string } | HitPopup | ArticlePopup
  | { readonly kind: "row"; readonly root: string; /** For a row of a single article in an open thread. */ readonly article?: number };

export interface PopupItem {
  readonly label: string;
  readonly run: () => void;
  /** The command that it is, which may have a key. */
  readonly command?: CommandId;
}

export function placed(app: App, popup: PopupAt): Popup | undefined {
  if (popup.kind === "group" || popup.kind === "hit" || popup.kind === "article") {
    return popup;
  }
  if (popup.kind === "later") {
    const article = app.state.later?.articles[popup.at];
    return article && { kind: "later", key: keyOf(article) };
  }
  const row = app.state.visit && rowsOf(app.state.visit)[popup.at];
  return row && { kind: "row", root: row.source.root, ...(row.article === undefined ? {} : { article: row.first.number }) };
}

/** Where it is now, or -1. */
function atOf(app: App, popup: Exclude<Popup, { kind: "group" | "hit" | "article" }>): number {
  if (popup.kind === "later") {
    return app.state.later?.articles.findIndex((article) => keyOf(article) === popup.key) ?? -1;
  }
  return rowsIn(app).findIndex((row) => row.source.root === popup.root && (popup.article === undefined ? row.article === undefined : row.article !== undefined && row.first.number === popup.article));
}

const rowsIn = (app: App): readonly Row[] => (app.state.visit ? rowsOf(app.state.visit) : []);

/** What can be done with the article on the screen: with a button above it, and in its menu. */
export function articleActions(app: App): { readonly shown: readonly CommandId[]; readonly menu: readonly CommandId[] } {
  const { article, state: { place, narrow } } = app;
  if (!article) {
    return { shown: [], menu: [] };
  }
  const all = ([
    ["followUp", app.mayPost], ["mailAuthor", true],
    ["answered", (article.answers?.groups.length ?? 0) > 0], ["tree", true], ["thread", place.screen === "search" && !place.thread], ["later", narrow],
    ["rule", true], ["source", app.placeOfShown() !== undefined], ["cancelArticle", article.canCancel === true],
  ] as const).flatMap(([id, here]) => (here ? [id] : []));
  const inMenu: readonly CommandId[] = !app.iconButtons ? ["mailAuthor", "answered", "rule", "source", "cancelArticle"] : narrow ? ["rule", "source", "cancelArticle"] : ["cancelArticle"];
  return { shown: all.filter((id) => !inMenu.includes(id)), menu: all.filter((id) => inMenu.includes(id)) };
}

export function actionText(app: App, id: CommandId): string {
  if (id === "answered") {
    const { article, state: { visit } } = app;
    const number = article?.answers?.groups.find(({ group }) => group === app.placeOfShown()?.group)?.number;
    return texts.answers((number !== undefined && visit && find(visit, number)?.article.from) || "");
  }
  return ({
    followUp: texts.answer, mailAuthor: texts.mailAuthor, tree: texts.tree, thread: texts.wholeThreadShort, later: texts.keep,
    rule: texts.hideOrSelect, source: texts.source, cancelArticle: texts.cancelArticle,
  } as Partial<Record<CommandId, string>>)[id] ?? "";
}

export function titleOf(app: App, popup: Popup): string {
  if (popup.kind === "article") {
    return app.article ? headerOf(app.article.headers, "Subject") || texts.articleMenu : "";
  }
  if (popup.kind === "group") {
    return popup.name;
  }
  if (popup.kind === "later") {
    return app.state.later?.articles[atOf(app, popup)]?.subject ?? "";
  }
  if (popup.kind === "hit") {
    const row = rowOf(app, popup.key);
    return !row ? "" : "subject" in row ? (row as Hit).subject || row.from : row.from;
  }
  const row = rowsIn(app)[atOf(app, popup)];
  return !row ? "" : row.article === undefined ? row.source.subject : `${row.first.from}, ${row.source.subject}`;
}

export function itemsOf(app: App, popup: Popup): readonly PopupItem[] {
  if (popup.kind === "article") {
    return articleActions(app).menu.map((command) => ({ label: actionText(app, command), command, run: () => app.run(command) }));
  }
  if (popup.kind === "group") {
    const { name } = popup;
    const names = (app.state.groups?.groups ?? []).map((group) => group.name);
    return [
      ...([-1, 1] as const).filter((by) => moveBy(names, name, by)).map((by) => ({ label: by < 0 ? texts.up : texts.down, run: () => app.moveGroup(name, by) })),
      { label: texts.unsubscribe, run: () => app.unsubscribe(name) },
    ];
  }
  if (popup.kind === "hit") {
    const { key } = popup;
    const row = rowOf(app, key);
    const { place } = app.state;
    return !row ? [] : [
      { label: texts.readHere, run: () => openRow(app, key) },
      ...(place.screen === "search" && !place.thread ? [{ label: texts.wholeThread, run: () => openThread(app, key) }] : []),
      { label: row.state === "read" ? texts.markUnread : texts.markRead, run: () => markRow(app, key, row.state === "read" ? "unread" : "read") },
      { label: row.state === "later" ? texts.keepNoLonger : texts.keep, run: () => keepRow(app, key) },
      { label: texts.hideOrSelect, run: () => void ruleOfArticle(app, row) },
      { label: texts.goToGroup(row.group), run: () => app.go({ screen: "group", group: row.group }) },
    ];
  }
  const at = atOf(app, popup);
  if (at < 0) {
    return [];
  }
  if (popup.kind === "later") {
    const article = app.state.later!.articles[at]!;
    return [
      { label: texts.readHere, run: () => openLater(app, at) },
      { label: texts.keepNoLonger, run: () => releaseLater(app, at) },
      { label: texts.markRead, run: () => releaseLater(app, at, "read") },
      { label: texts.hideOrSelect, run: () => void ruleOfArticle(app, article) },
    ];
  }
  const row = rowsIn(app)[at]!;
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
