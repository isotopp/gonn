// A gonn for the tests: it answers with the examples of the reference, and
// notes what it was asked. A test replaces single calls.

import { vi } from "vitest";
import article from "../../../../internal/readerapi/testdata/article.json";
import all from "../../../../internal/readerapi/testdata/groups-all.json";
import groups from "../../../../internal/readerapi/testdata/groups.json";
import menu from "../../../../internal/readerapi/testdata/menu.json";
import session from "../../../../internal/readerapi/testdata/session.json";
import settings from "../../../../internal/readerapi/testdata/settings.json";
import { ApiError, type Api, type Article, type GroupList, type KnownGroup, type MarksRequest, type Menu } from "./api";
import { App } from "./app";
import type { KeyPress } from "./keys";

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
    settings: async () => settings,
    saveSettings: async () => undefined,
    ...replace,
  };
  return Object.fromEntries(Object.entries(calls).map(([name, call]) => [name, vi.fn(call)])) as unknown as {
    [Name in keyof Api]: ReturnType<typeof vi.fn<Api[Name]>>;
  };
}

export function testApp(replace: Partial<Api> = {}, hash = "") {
  const api = fakeApi(replace);
  const address = {
    hash,
    read: () => address.hash,
    write: (next: string) => void (address.hash = next),
  };
  return { app: new App({ api, address }), api, address };
}

/** A key of a US keyboard; "X" is Shift and x. */
export function key(name: string, more: Partial<KeyPress> = {}): KeyPress {
  const code = /^[a-z]$/i.test(name) ? `Key${name.toUpperCase()}` : name === " " ? "Space" : name;
  return { key: name, code, shift: /^[A-Z]$/.test(name), ctrl: false, meta: false, alt: false, repeat: false, caps: false, ...more };
}

/** Lets all answers that are ready arrive. */
export const settled = () => new Promise<void>((done) => setTimeout(done, 0));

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
