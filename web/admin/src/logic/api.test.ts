import { describe, expect, it } from "vitest";
import page from "../../../dist/admin/v1/index.html?raw";
import errors from "../../../../internal/adminapi/examples/errors.json";
import refused from "../../../../internal/adminapi/examples/moderators-refused.json";
import { ApiError, buildOf, createApi, errorText, refreshHeader, unreachable, withQuery } from "./api";
import { offline, refusal } from "./testing";

it("each request names the build that gonn finds in the page", async () => {
  const script = /<script[^>]* src="([^"]*)"/.exec(page)![1]!;
  const build = buildOf(`https://news.example${script}`);
  expect(build).toMatch(/^index-[\w-]+$/);
  const sent: [string, RequestInit][] = [];
  const api = createApi(build, async (url, init) => {
    sent.push([String(url), init!]);
    return new Response("{}");
  });
  await api("GET", "/site", { headers: refreshHeader });
  await api("POST", "/session", { body: { name: "kris" } });
  expect(sent.map(([url, { method, headers, body }]) => [method, url, headers, body])).toEqual([
    ["GET", "/admin/api/site", { "Gonn-Build": build, "Gonn-Refresh": "1" }, undefined],
    ["POST", "/admin/api/session", { "Gonn-Build": build, "Content-Type": "application/json" }, '{"name":"kris"}'],
  ]);
});

it("a query leaves out what is not set, and escapes the rest", () => {
  expect(withQuery("/journal", { by: "a&b", about: "", limit: 7, from: undefined })).toBe("/journal?by=a%26b&limit=7");
  expect(withQuery("/metrics/history", { series: ["a", "b"] })).toBe("/metrics/history?series=a&series=b");
  expect(withQuery("/site")).toBe("/site");
});

describe("an error", () => {
  it("about a text has the line that is wrong", async () => {
    const api = createApi("b", async () => new Response(JSON.stringify(refused), { status: 422 }));
    await expect(api("PUT", "/moderators", { body: { text: "x" } })).rejects.toMatchObject({ code: "refused", message: refused.error.text, line: 2 });
  });

  it("has gonn's words, unless the frame shows what to do", () => {
    for (const { error: { code, text } } of errors) {
      expect(errorText(refusal(code))).toBe(["no_session", "no_accounts", "reload"].includes(code) ? "" : text);
    }
  });

  it("of a lockout says when to come back", () => {
    expect(errorText(new ApiError(429, "locked_out", "Try again later.", 850))).toBe("Try again later. That is in 15 minutes.");
  });

  it("of a page without its interface names the switch", () => {
    expect(errorText(new ApiError(404, "unknown", ""))).toContain("web.admin");
  });

  it("of the app itself says nothing about its cause", () => {
    expect(errorText(new TypeError("x is undefined"))).not.toContain("undefined");
  });

  it("means that gonn is away only if gonn did not write it", () => {
    expect([offline(), new ApiError(502, "no_json", ""), new ApiError(503, "unknown", "")].map(unreachable)).toEqual([true, true, true]);
    expect(errors.map(({ error }) => unreachable(refusal(error.code)))).not.toContain(true);
  });
});
