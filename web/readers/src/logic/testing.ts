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
