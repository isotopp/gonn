import { describe, expect, it } from "vitest";
import article from "../../../../internal/readerapi/testdata/article.json";
import all from "../../../../internal/readerapi/testdata/groups-all.json";
import groups from "../../../../internal/readerapi/testdata/groups.json";
import marks from "../../../../internal/readerapi/testdata/marks.json";
import marksRequest from "../../../../internal/readerapi/testdata/marks-request.json";
import menu from "../../../../internal/readerapi/testdata/menu.json";
import noSession from "../../../../internal/readerapi/testdata/error.json";
import session from "../../../../internal/readerapi/testdata/session.json";
import sessionRequest from "../../../../internal/readerapi/testdata/session-request.json";
import settings from "../../../../internal/readerapi/testdata/settings.json";
import settingsRequest from "../../../../internal/readerapi/testdata/settings-request.json";
import conflict from "../../../../internal/readerapi/testdata/subscriptions-conflict.json";
import subscriptions from "../../../../internal/readerapi/testdata/subscriptions-request.json";
import { ApiError, createApi, partPath, sourcePath, type MarksRequest } from "./api";

interface Sent {
  method: string;
  url: string;
  body?: unknown;
  init: RequestInit;
}

function server(...answers: (Response | "broken")[]) {
  const sent: Sent[] = [];
  const slept: number[] = [];
  const api = createApi({
    fetch: async (url, init) => {
      sent.push({
        method: init!.method!,
        url: String(url),
        init: init!,
        ...(init!.body ? { body: JSON.parse(String(init!.body)) } : {}),
      });
      const answer = answers.shift();
      if (answer === undefined || answer === "broken") {
        throw new TypeError("Failed to fetch");
      }
      return answer;
    },
    sleep: async (ms) => void slept.push(ms),
  });
  return { api, sent, slept };
}

const json = (body: unknown, status = 200, headers = {}) => new Response(JSON.stringify(body), { status, headers });
const refusal = (code: string, status: number, after?: number) =>
  json({ error: { code, text: `Text of ${code}.` } }, status, after ? { "Retry-After": String(after) } : {});
const failure = async (promise: Promise<unknown>) => {
  const error = await promise.then(() => undefined, (reason: unknown) => reason);
  expect(error).toBeInstanceOf(ApiError);
  return error as ApiError;
};

describe("the calls", () => {
  it("send what the reference says and return gonn's answers", async () => {
    const done = () => new Response(null, { status: 204 });
    const { api, sent } = server(
      json(session), json(session), done(), json(groups), json(all), json(subscriptions), json(menu), json(menu),
      json(article), json(article), json(article), json(marks), json(settings), done(),
    );
    expect(await api.login(sessionRequest.username, sessionRequest.password)).toEqual(session);
    expect((await api.session()).motd).toBe("Welcome.\n");
    await api.logout();
    expect((await api.groups()).groups[0]?.unread).toBe(6);
    expect((await api.allGroups())[2]?.subscribed).toBe(false);
    expect(await api.subscribe(subscriptions)).toEqual(subscriptions);
    expect((await api.menu("local.talk")).threads[0]?.articles[1]?.why).toEqual({ rule: 1 });
    await api.menu("local.c++", true);
    expect((await api.article("local.talk", 2)).parts).toHaveLength(4);
    await api.article("local.talk", 2, "koi8-r");
    await api.articleById("<a/b@example.net>");
    expect((await api.marks(marksRequest as unknown as MarksRequest)).groups[1]).toEqual({ name: "local.other", unread: 1 });
    expect(await api.settings()).toEqual(settings);
    await api.saveSettings(settingsRequest);

    expect(sent.map(({ method, url }) => `${method} ${url.replace("/readers/api/v1", "")}`)).toEqual([
      "POST /session", "GET /session", "DELETE /session", "GET /groups", "GET /groups?all=1", "PUT /subscriptions",
      "GET /groups/local.talk/menu", "GET /groups/local.c%2B%2B/menu?all=1",
      "GET /groups/local.talk/articles/2", "GET /groups/local.talk/articles/2?charset=koi8-r",
      "GET /articles/%3Ca%2Fb%40example.net%3E", "POST /marks", "GET /settings", "PUT /settings",
    ]);
    expect(sent[0]?.body).toEqual(sessionRequest);
    expect(sent[11]?.body).toEqual(marksRequest);
    for (const { init, body } of sent) {
      expect(init.headers).toEqual(body === undefined ? {} : { "Content-Type": "application/json" });
    }
  });

  it("escape a group in the paths of parts and sources", () => {
    expect(partPath("local.c++", 2, 3, true)).toBe("/readers/api/v1/groups/local.c%2B%2B/articles/2/parts/3?inline=1");
    expect(sourcePath("a", 2)).toBe("/readers/api/v1/groups/a/articles/2/source");
  });

  it("outlive the page when it closes", async () => {
    const { api, sent } = server(json(marks));
    await api.marks({ group: "local.talk", read: [1] }, true);
    expect(sent[0]?.init.keepalive).toBe(true);
  });
});

describe("errors", () => {
  it("have gonn's code and text", async () => {
    const error = await failure(server(json(noSession, 401)).api.groups());
    expect([error.status, error.code, error.message]).toEqual([401, "no_session", "Log in first."]);
  });

  it("carry the present list of a conflict", async () => {
    const error = await failure(server(json(conflict, 409)).api.subscribe(subscriptions));
    expect(error.present).toEqual(conflict.present);
  });

  it("without an answer are offline, and nothing is sent again", async () => {
    const { api, sent } = server("broken");
    expect((await failure(api.groups())).offline).toBe(true);
    expect(sent).toHaveLength(1);
  });

  it("from something other than gonn are no crash", async () => {
    expect((await failure(server(new Response("<h1>Bad gateway</h1>", { status: 502 })).api.groups())).code).toBe("unknown");
    expect((await failure(server(new Response("<h1>Hotel</h1>")).api.groups())).code).toBe("no_json");
  });
});

describe("a busy server", () => {
  it.each([["too_many_requests", 429], ["busy", 503], ["unavailable", 503]])(
    "that says %s gets the request again after Retry-After, a little later each time", async (code, status) => {
      const { api, sent, slept } = server(refusal(code, status, 1), refusal(code, status, 2), json(marks));
      await api.marks({ group: "local.talk", read: [1] });
      expect(sent.map((request) => request.body)).toEqual(Array(3).fill({ group: "local.talk", read: [1] }));
      expect(slept).toEqual([1250, 2500]);
    });

  it("is left alone after four attempts", async () => {
    const { api, sent } = server(...Array.from({ length: 9 }, () => refusal("busy", 503, 1)));
    expect((await failure(api.groups())).code).toBe("busy");
    expect(sent).toHaveLength(4);
  });

  it("is not a lockout, which is told at once", async () => {
    const { api, sent } = server(refusal("locked_out", 429, 900));
    expect((await failure(api.login("a", "b"))).retryAfter).toBe(900);
    expect(sent).toHaveLength(1);
  });
});
