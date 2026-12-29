// A gonn for the tests: it answers with the examples of the reference, and
// notes what it was asked. A test replaces single calls.

import { vi } from "vitest";
import article from "../../../../internal/readerapi/testdata/article.json";
import all from "../../../../internal/readerapi/testdata/groups-all.json";
import groups from "../../../../internal/readerapi/testdata/groups.json";
import menu from "../../../../internal/readerapi/testdata/menu.json";
import rules from "../../../../internal/readerapi/testdata/rules.json";
import session from "../../../../internal/readerapi/testdata/session.json";
import search from "../../../../internal/readerapi/testdata/search.json";
import thread from "../../../../internal/readerapi/testdata/thread.json";
import settings from "../../../../internal/readerapi/testdata/settings.json";
import { ApiError, type Api, type Article, type ArticleState, type GroupList, type KnownGroup, type MarksRequest, type Menu, type MenuArticle, type Range, type Rule, type SearchAnswer, type ThreadAnswer } from "./api";
import { App } from "./app";
import type { KeyPress } from "./keys";
import { rangesOf } from "./marks";

export function refusal(code: string, status: number, retryAfter = 0): ApiError {
  return new ApiError(status, code, `Text of ${code}.`, retryAfter);
}

export const offline = () => new ApiError(0, "offline", "");

export function fakeApi(replace: Partial<Api> = {}) {
  const calls: Api = {
    login: async () => session,
    session: async () => session,
    logout: async () => undefined,
    groups: async () => groups as GroupList,
    allGroups: async () => all.groups as KnownGroup[],
    subscribe: async (list) => ({ version: `${list.version}+`, groups: list.groups }),
    menu: async (group) => ({ ...(menu as unknown as Menu), group }),
    article: async () => article as unknown as Article,
    articleById: async () => article as unknown as Article,
    marks: async (marks: MarksRequest) => ({ groups: [{ name: marks.group, unread: 0 }] }),
    later: async () => ({ articles: [], more: false }),
    search: async () => search as SearchAnswer,
    thread: async () => thread as ThreadAnswer,
    rules: async () => rules.rules as Rule[],
    addRule: async (rule) => ({ ...rule, id: 9 }),
    changeRule: async (id, rule) => ({ ...rule, id }),
    deleteRule: async () => undefined,
    post: async ({ key }) => ({ messageId: `<${key}@news.example>`, result: "filed" }),
    cancel: async () => undefined,
    settings: async () => settings,
    saveSettings: async () => undefined,
    ...replace,
  };
  return Object.fromEntries(Object.entries(calls).map(([name, call]) => [name, vi.fn(call)])) as unknown as {
    [Name in keyof Api]: ReturnType<typeof vi.fn<Api[Name]>>;
  };
}

/** What a browser keeps beyond a reload. */
export function memory(value?: string) {
  const store = {
    value,
    read: () => store.value,
    write: (text: string | undefined): boolean => {
      store.value = text;
      return true;
    },
  };
  return store;
}

export function testApp(replace: Partial<Api> = {}, hash = "", drafts = memory()) {
  const api = fakeApi(replace);
  // Like the browser's history: a new entry has no state.
  const address = {
    hash,
    state: null as unknown,
    /** The entries below the present one. */
    below: [] as { hash: string; state: unknown }[],
    read: () => address.hash,
    write: (next: string) => {
      address.below.push({ hash: address.hash, state: address.state });
      address.replace(next);
    },
    replace: (next: string) => {
      address.hash = next;
      address.state = null;
    },
    back: () => {
      Object.assign(address, address.below.pop());
      app.addressChanged();
    },
    remember: (state: unknown) => void (address.state = state),
    recall: () => address.state,
  };
  const open = vi.fn<(url: string) => void>();
  const mail = vi.fn<(url: string) => void>();
  // An article with so many more screens below.
  const page = {
    below: 0,
    above: 0,
    more: () => page.below > 0,
    forward: () => { page.below--; page.above++; },
    backward: () => (page.above > 0 ? (page.below++, page.above--, true) : false),
    line: vi.fn(),
  };
  const message = { held: false };
  const app: App = new App({ api, address, page, open, mail, drafts, onMessage: () => message.held, sleep: async () => undefined });
  return { app, api, address, page, open, mail, message };
}

/** A key of a US keyboard; "X" is Shift and x. */
export function key(name: string, more: Partial<KeyPress> = {}): KeyPress {
  const code = /^[a-z]$/i.test(name) ? `Key${name.toUpperCase()}` : name === " " ? "Space" : name;
  return { key: name, code, shift: /^[A-Z]$/.test(name), ctrl: false, meta: false, alt: false, repeat: false, ...more };
}

/** Lets all answers that are ready arrive, without a timer. */
export async function settled(): Promise<void> {
  for (let i = 0; i < 100; i++) {
    await Promise.resolve();
  }
}

/** A menu of threads T1, T2 and so on with so many articles, numbered through. */
export function menuOf(sizes: readonly number[], group = "local.talk", more: Partial<Menu> = {}): Menu {
  let number = 0;
  const threads = sizes.map((size, at) => ({
    root: `<t${at + 1}@example.net>`,
    subject: `T${at + 1}`,
    articles: Array.from({ length: size }, (_, depth) => ({
      number: ++number, from: "Anna", date: "2026-12-16T08:10:00Z", lines: 3, depth, state: "unread" as const,
    })),
  }));
  return { group, through: number, olderUnread: 0, hidden: 0, hiddenArticles: [], threads, ...more };
}

/** A gonn with these threads in its groups, that counts and keeps marks. */
export function fakeSite(sizes: Readonly<Record<string, readonly number[]>>, menus: Readonly<Record<string, Partial<Menu>>> = {}, most = 5000) {
  const states = new Map(Object.entries(sizes).map(([name, threads]) =>
    [name, new Map(Array.from({ length: threads.reduce((sum, size) => sum + size, 0) }, (_, at): [number, ArticleState] => [at + 1, "unread"]))]));
  const unread = (name: string) => [...states.get(name)!.values()].filter((state) => state !== "read").length;
  let subscribed: readonly string[] = [...states.keys()];
  let version = 1;
  let rules: Rule[] = [];
  let lastRule = 0;
  let kept: readonly string[] = [];
  const site: Partial<Api> = {
    subscribe: async (list) => {
      subscribed = list.groups;
      return { version: `${++version}`, groups: subscribed };
    },
    groups: async () => ({ version: `${version}`, groups: subscribed.map((name) => ({ name, description: "", posting: "open", unread: unread(name) })) }),
    rules: async () => rules,
    addRule: async (rule) => {
      const same = rules.find(({ effect, field, value, groups }) => effect === rule.effect && field === rule.field && value === rule.value && groups === rule.groups);
      const added = { ...rule, id: same?.id ?? ++lastRule };
      rules = same ? rules.map((other) => (other === same ? added : other)) : [...rules, added];
      return added;
    },
    changeRule: async (id, rule) => {
      const changed = { ...rule, id };
      if (!rules.some((other) => other.id === id)) {
        throw refusal("not_found", 404);
      }
      rules = rules.map((other) => (other.id === id ? changed : other));
      return changed;
    },
    deleteRule: async (id) => {
      if (!rules.some((rule) => rule.id === id)) {
        throw refusal("not_found", 404);
      }
      rules = rules.filter((rule) => rule.id !== id);
    },
    menu: async (group, { all = false, hidden: withHidden = false } = {}) => {
      const menu = menuOf(sizes[group]!, group, menus[group]);
      const there = [...states.get(group)!].filter(([, state]) => all || state !== "read").map(([number]) => number);
      const newest = new Set(there.slice(-most));
      const threads = menu.threads.map((thread) => ({
        ...thread,
        articles: thread.articles.map((article) => ({ ...article, state: states.get(group)!.get(article.number)! })).filter(({ number }) => newest.has(number)),
      }));
      // Selecting beats hiding, and marks of the user beat both. An author is "name@example.net" in lower case.
      const ruled = threads.map((thread) => {
        const articles = thread.articles.map((article) => {
          const rule = (effect: Rule["effect"]) => rules.find((rule) => rule.effect === effect && ["*", group].includes(rule.groups) &&
            rule.value.toLowerCase() === { thread: thread.root, subject: thread.subject, author: `${article.from}@example.net` }[rule.field].toLowerCase());
          const [selects, hides] = [rule("select"), rule("hide")];
          return article.state !== "unread" ? article : selects ? { ...article, state: "selected" as const, why: { rule: selects.id } }
            : hides ? { ...article, hidden: true, why: { rule: hides.id } } : article;
        });
        return { ...thread, articles };
      }).filter(({ articles }) => articles.length > 0);
      const isHidden = (article: MenuArticle) => article.hidden === true;
      const hiddenArticles = rules.length === 0 ? menu.hiddenArticles : rangesOf(ruled.flatMap(({ articles }) => articles.filter(isHidden).map(({ number }) => number)))
        .map((range): Range => (typeof range === "number" ? [range, range] : range));
      return {
        ...menu,
        olderUnread: menu.olderUnread + there.length - newest.size,
        hiddenArticles,
        hidden: rules.length === 0 ? menu.hidden : ruled.filter(({ articles }) => articles.every(isHidden)).length,
        threads: withHidden ? ruled : ruled.map((thread) => ({ ...thread, articles: thread.articles.filter((article) => !isHidden(article)) })).filter(({ articles }) => articles.length > 0),
      };
    },
    marks: async ({ group, ...lists }) => {
      for (const state of ["read", "unread", "selected", "later"] as const) {
        for (const range of lists[state] ?? []) {
          const [first, last] = typeof range === "number" ? [range, range] : range;
          for (let number = first; number <= last; number++) {
            if (states.get(group)!.has(number)) {
              const name = `${group}/${number}`;
              if (state !== "later" || !kept.includes(name)) {
                kept = [...(state === "later" ? [name] : []), ...kept.filter((other) => other !== name)];
              }
              states.get(group)!.set(number, state);
            }
          }
        }
      }
      return { groups: [{ name: group, unread: unread(group) }] };
    },
    later: async () => ({
      articles: kept.map((name) => {
        const [group, number] = [name.split("/")[0]!, Number(name.split("/")[1])];
        const { subject, articles } = menuOf(sizes[group]!).threads.find(({ articles }) => articles.some((article) => article.number === number))!;
        return { group, number, subject, from: "Anna", date: articles[0]!.date };
      }),
      more: false,
    }),
    settings: async () => ({}),
  };
  return { site, states };
}
