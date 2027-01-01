// Rules that select or hide. gonn applies them when it makes a menu; the app
// asks it again after each change, and the open menu follows.

import { ApiError, type Article, type GroupNumber, type Rule, type RuleRequest } from "./api";
import type { App } from "./app";
import { headerOf } from "./article";
import { followRules } from "./reading";
import type { ArticleRef } from "./shelf";
import { texts } from "./texts";
import { dayOf } from "./time";
import type { Action } from "./undo";
import { choose, hiddenThreads, isHidden, type Visit } from "./visit";

/** What a rule can be made of. */
export interface Subject {
  readonly group: string;
  /** The Message-ID that the thread began with. */
  readonly root: string;
  readonly subject: string;
  /** The name of the author, as the menu has it. */
  readonly from: string;
  /** Has the address of the author. */
  readonly article?: ArticleRef;
}

export interface Draft extends Subject {
  /** The rule that is changed, or undefined for a new one. */
  readonly rule?: Rule;
  /** The rules before this one, once gonn has told them. Without them undo could delete an older rule that says the same. */
  readonly known?: readonly Rule[];
  /** What the reader types, for a rule that no article gives. */
  readonly typed?: string;
  readonly effect: Rule["effect"];
  readonly field: Rule["field"];
  readonly where: "group" | "all" | "other";
  /** The pattern for `other`. */
  readonly groups: string;
  /** null for ever, and `keep` for the end that the rule has. */
  readonly days: number | null | "keep";
  readonly busy: boolean;
  readonly error: string;
}

/** K and Enter: the thread, in this group, for a month. So the list of rules does not grow for ever. */
export function draftOf(subject: Subject): Draft {
  return { ...subject, effect: "hide", field: "thread", where: "group", groups: "", days: 30, busy: false, error: "" };
}

export function draftOfRule(rule: Rule, name: string): Draft {
  return {
    ...draftOf({ group: "", root: rule.value, subject: name, from: rule.value }),
    rule, effect: rule.effect, field: rule.field, where: rule.groups === "*" ? "all" : "other", groups: rule.groups, days: "keep",
  };
}

/** A rule from nothing but what the reader types. Nobody knows the Message-ID of a thread, so that is no choice. */
export function emptyDraft(): Draft {
  return { ...draftOf({ group: "", root: "", subject: "", from: "" }), field: "author", where: "all", typed: "" };
}

const day = 86_400_000;

export function requestOf(draft: Draft, address: string, now: number): RuleRequest {
  const { rule, effect, field, where, group, groups, days, typed } = draft;
  return {
    effect, field,
    value: rule ? rule.value : typed !== undefined ? (field === "author" ? addressOf(typed) : typed.trim()) : { thread: draft.root, subject: draft.subject, author: address }[field],
    groups: where === "all" ? "*" : where === "group" ? group : groups.trim(),
    expires: days === "keep" ? rule!.expires : days === null ? null : new Date(now + days * day).toISOString().replace(/\.\d+Z$/, "Z"),
  };
}

/** The address in a decoded `From` field. Its name can have commas and quotes, which nothing protects after decoding. */
export function addressOf(from: string): string {
  const inBrackets = /<([^<>\s]+)>[^<>]*$/.exec(from)?.[1] ?? "";
  return [inBrackets, ...from.split(/[\s<>()",]+/)].find(hasAt) ?? "";
}

/** Whether there is an @ with something on both sides. A pattern for that would try each place in a long text as the beginning. */
function hasAt(word: string): boolean {
  const at = word.indexOf("@", 1);
  return at > 0 && at < word.length - 1;
}

/** The Message-ID that the thread of an article began with, as far as it tells. */
export function rootOf({ headers, messageId }: Article): string {
  return /<[^<>\s]+>/.exec(headerOf(headers, "References"))?.[0] ?? messageId;
}

const requestFrom = ({ effect, field, value, groups, expires }: Rule): RuleRequest => ({ effect, field, value, groups, expires });

/** The rule in words, with the subject of its thread if that is known. */
export function textOf({ effect, field, value, groups, expires }: Rule, name: string | undefined): string {
  return texts.rule(effect, field, field === "thread" ? name : value, value, groups === "*" ? texts.inAllGroups : groups, expires ? dayOf(expires) : "");
}

// ---------- the list ----------

export async function loadRules(app: App): Promise<void> {
  app.set({ rulesProblem: "" });
  try {
    app.set({ rules: await app.mine.api.rules() });
    if (app.state.place.screen === "rules") {
      void loadNames(app);
    }
  } catch (error) {
    app.failed(error, (rulesProblem) => app.set({ rulesProblem }));
  }
}

/** Finds the subjects of threads that rules name by Message-ID, one after the other. */
async function loadNames(app: App): Promise<void> {
  const { subjects, shelf } = app.mine;
  for (const { field, value } of app.state.rules ?? []) {
    if (field === "thread" && !subjects.has(value)) {
      subjects.set(value, "");
      const slot = await shelf.load({ messageId: value });
      if (slot.status === "ready") {
        subjects.set(value, headerOf(slot.article.headers, "Subject"));
        app.set({});
      } else if (slot.status === "failed") {
        subjects.delete(value);
        return; // Each of the others would fail too.
      }
    }
  }
}

// ---------- the dialogue ----------

export function openRule(app: App, subject: Subject): void {
  app.mine.subjects.set(subject.root, subject.subject);
  app.set({ dialog: "rule", draft: draftOf(subject) });
  if (subject.article) {
    void app.mine.shelf.load(subject.article); // For the address.
  }
  app.mine.api.rules().then((rules) => {
    app.set({ rules });
    const { draft } = app.state;
    if (draft?.root === subject.root && !draft.rule && !draft.known && !draft.busy) {
      app.set({ draft: { ...draft, known: rules } });
    }
  }).catch((error: unknown) => app.failed(error, () => undefined));
}

/** Asks for a rule about an article of a list, which does not tell where its thread began: the article does. */
export async function ruleOfArticle(app: App, { group, number }: GroupNumber): Promise<void> {
  const { place } = app.state;
  const ref = { group, number };
  const slot = await app.mine.shelf.load(ref);
  if (app.state.place !== place || app.state.dialog) {
    return; // The reader does something else by now.
  }
  if (slot.status !== "ready") {
    return app.say(slot.status === "gone" ? texts.articleGone : texts.articleNotHere);
  }
  const { article } = slot;
  openRule(app, { group, root: rootOf(article), subject: headerOf(article.headers, "Subject"), from: headerOf(article.headers, "From"), article: ref });
}

/** What is missing in a rule that the reader types. */
function missing({ typed, field }: Draft): string {
  return typed === undefined ? "" : field === "author" ? (addressOf(typed) ? "" : texts.ruleNeedsAddress) : typed.trim() ? "" : texts.ruleNeedsSubject;
}

/** The address of the author that the dialogue is about, once the article is here. */
export function authorOf(app: App, { article, rule, from }: Draft): string {
  const slot = article && app.mine.shelf.get(article);
  return rule ? from : slot?.status === "ready" ? addressOf(headerOf(slot.article.headers, "From")) : "";
}

export async function makeRule(app: App): Promise<void> {
  const draft = app.state.draft;
  if (!draft || draft.busy) {
    return;
  }
  const error = missing(draft);
  if (error) {
    return app.set({ draft: { ...draft, error } });
  }
  const refuse = (error: string) => {
    const { draft: now } = app.state;
    if (now?.busy) {
      app.set({ draft: { ...now, busy: false, error } });
    } else {
      app.say(error);
    }
  };
  const { api, shelf } = app.mine;
  app.set({ draft: { ...draft, busy: true, error: "" } });
  let now: Rule;
  let known = draft.known;
  try {
    if (!draft.rule && !known) {
      known = await api.rules();
      const { draft: open } = app.state;
      if (open?.busy) {
        app.set({ draft: { ...open, known } });
      }
    }
    if (draft.field === "author" && draft.article) {
      await shelf.load(draft.article);
      if (!authorOf(app, draft)) {
        return refuse(texts.noAddress);
      }
    }
    const request = requestOf(draft, authorOf(app, draft), Date.now());
    now = draft.rule ? await api.changeRule(draft.rule.id, request) : await api.addRule(request);
  } catch (error) {
    return app.failed(error, refuse);
  }
  if (app.state.draft?.busy) {
    app.closeDialog();
  }
  const was = draft.rule ?? known?.find(({ id }) => id === now.id);
  await changed(app, { now, ...(was ? { was } : {}) }, draft);
  if (app.state.place.screen === "rules") {
    app.setCursor(`${now.id}`);
  }
}

export async function deleteRule(app: App, rule: Rule): Promise<void> {
  try {
    await app.mine.api.deleteRule(rule.id);
  } catch (error) {
    if (!(error instanceof ApiError && error.code === "not_found")) {
      return app.failed(error);
    }
  }
  if (app.state.dialog === "rule") {
    app.closeDialog();
  }
  await changed(app, { was: rule });
}

// ---------- what follows ----------

/** `was` without `now` was deleted, and `now` without `was` is new. */
export interface RuleChange {
  readonly was?: Rule;
  readonly now?: Rule;
}

async function changed(app: App, rule: RuleChange, draft?: Draft): Promise<void> {
  const { visit, place } = app.state;
  const open = place.screen === "group" && visit ? visit : undefined;
  const after = open && draft && !draft.rule && draft.effect === "hide" ? release(open, draft) : open;
  const action: Action = { rule, before: open, after, ...(open ? {} : { place }) };
  // gonn makes no rule that has ended already.
  const ended = !rule.now && !!rule.was?.expires && Date.parse(rule.was.expires) <= Date.now();
  if (!ended) {
    app.record(action);
  }
  if (open && after && after !== open) {
    app.step(after);
  }
  const followed = await follow(app, rule);
  // An action since then would be the one that the button takes back.
  const last = app.mine.actions[app.mine.actions.length - 1] === action;
  app.say(!rule.now ? texts.ruleDeleted : followed && rule.now ? effectText(rule.now.effect, followed.before, followed.after) : texts.ruleMade, last);
}

/**
 * gonn never hides what the reader selected himself. But who selects a thread
 * and then hides it means the last of both.
 */
function release(visit: Visit, { root, field, from }: Draft): Visit {
  const thread = visit.menu.threads.find((thread) => thread.root === root);
  const numbers = (thread?.articles ?? []).filter((article) => (field !== "author" || article.from === from) && visit.marks.get(article.number) === "selected").map(({ number }) => number);
  if (numbers.length === 0) {
    return visit;
  }
  const { reading, ...next } = choose(visit, numbers, false);
  return reading ? { ...next, reading: { ...reading, queue: reading.queue.filter((number, at) => at <= reading.at || !numbers.includes(number)) } } : next;
}

function effectText(effect: Rule["effect"], before: Visit, after: Visit): string {
  if (effect === "hide") {
    const threads = hiddenThreads(after) - hiddenThreads(before);
    const articles = [...after.marks.keys()].filter((number) => isHidden(after, number) && !isHidden(before, number)).length;
    return threads > 0 ? texts.threadsHidden(threads) : articles > 0 ? texts.articlesHidden(articles) : texts.nothingHidden;
  }
  const articles = [...after.chosen].filter((number) => !before.chosen.has(number)).length;
  return articles > 0 ? texts.selectedByRule(articles) : texts.nothingSelectedByRule;
}

/** Brings the list of rules and the open menu up to date. Returns the menu before and after, if it is still open. */
async function follow(app: App, { now, was }: RuleChange): Promise<{ before: Visit; after: Visit } | undefined> {
  const { mine } = app;
  const turn = ++mine.ruleTurn;
  mine.ahead.drop();
  const others = (app.state.rules ?? []).filter(({ id }) => id !== (now ?? was)!.id);
  app.set({ rules: [...others, ...(now ? [now] : [])].sort((a, b) => a.id - b.id) });
  if (app.state.place.screen !== "group") {
    mine.rulesMoved = true;
    return undefined;
  }
  return followInMenu(app, turn);
}

/** The reader is back from the list of rules. The menu that waited for him follows what he changed there. */
export function followLate(app: App): void {
  if (app.mine.rulesMoved && app.state.visit) {
    void followInMenu(app, app.mine.ruleTurn);
  }
}

async function followInMenu(app: App, turn: number): Promise<{ before: Visit; after: Visit } | undefined> {
  const { mine } = app;
  const asked = app.state.visit;
  mine.rulesMoved = false;
  if (!asked) {
    return undefined;
  }
  try {
    await mine.outbox.settled();
    const newer = await mine.api.menu(asked.menu.group, { hidden: true });
    const { visit } = app.state;
    if (visit?.menu !== asked.menu || turn !== mine.ruleTurn) {
      return undefined;
    }
    const after = followRules(visit, newer);
    app.set({ visit: after });
    return { before: visit, after };
  } catch (error) {
    app.failed(error, () => undefined); // The next menu has it.
    return undefined;
  }
}

/** Takes back a change of the rules. Returns whether another try makes sense. */
export async function undoRule(app: App, { now, was }: RuleChange): Promise<boolean> {
  const { api } = app.mine;
  let back: Rule | undefined;
  try {
    if (was) {
      back = now ? await api.changeRule(was.id, requestFrom(was)) : await api.addRule(requestFrom(was));
    } else {
      await api.deleteRule(now!.id);
    }
  } catch (error) {
    if (!(error instanceof ApiError && error.code === "not_found" && !was)) {
      app.failed(error, (why) => app.say(texts.ruleNotTakenBack(why)));
      return error instanceof ApiError && (error.passing || error.code === "no_session");
    }
  }
  if (now && (!back || back.id !== now.id)) {
    app.set({ rules: (app.state.rules ?? []).filter(({ id }) => id !== now.id) });
  }
  await follow(app, back ? { now: back } : { was: now! });
  return false;
}
