import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { Caller } from "./api";
import { App, probeWait } from "./app";
import { Loader, type LoadOptions } from "./loader";
import { full, offline, refusal, settled, testApp } from "./testing";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

async function loading(answer: unknown, options: LoadOptions = { every: 10_000 }) {
  const test = testApp({ "GET /stats": answer });
  await test.app.start();
  await settled();
  test.asked.length = 0;
  const loader = new Loader<unknown>(test.app, "/stats", options);
  loader.start();
  await settled();
  return { ...test, loader };
}

it("asks once at the start, which is a use of the session, and then by itself", async () => {
  const { asked, answers, loader } = await loading(1);
  expect(loader.state).toEqual({ data: 1, error: undefined, loading: false });
  answers["GET /stats"] = 2;
  await vi.advanceTimersByTimeAsync(20_000);
  expect(asked).toEqual(["GET /stats", "r GET /stats", "r GET /stats"]);
  expect(loader.state.data).toBe(2);
  loader.stop();
  await vi.advanceTimersByTimeAsync(60_000);
  expect(asked).toHaveLength(3);
});

it("asks only once without a time", async () => {
  const { asked } = await loading(1, { query: { by: "zoe" } });
  await vi.advanceTimersByTimeAsync(60_000);
  expect(asked).toEqual(["GET /stats?by=zoe"]);
});

it("asks for nothing while the page is hidden, and at once when it is shown again", async () => {
  const { app, asked } = await loading(1);
  app.setVisible(false);
  await vi.advanceTimersByTimeAsync(3_600_000);
  expect(asked).toEqual(["GET /stats"]);
  app.setVisible(true);
  await settled();
  expect(asked).toContain("r GET /stats");
});

it("does not ask at once if the page was hidden only for a moment", async () => {
  const { app, asked } = await loading(1);
  app.setVisible(false);
  app.setVisible(true);
  await settled();
  expect(asked).toEqual(["GET /stats", "r GET /session"]);
});

it("keeps what it has when gonn goes away, leaves the asking to the frame, and goes on after it", async () => {
  const { answers, asked, loader } = await loading(1);
  answers["GET /stats"] = answers["GET /session"] = offline();
  await vi.advanceTimersByTimeAsync(60_000);
  expect(loader.state).toEqual({ data: 1, error: undefined, loading: false });
  expect(asked.filter((path) => path.endsWith("/stats"))).toHaveLength(2);
  answers["GET /stats"] = 2;
  answers["GET /session"] = full;
  await vi.advanceTimersByTimeAsync(probeWait);
  expect(loader.state.data).toBe(2);
});

it("comes to its first answer too once gonn is back, also without a time", async () => {
  const { answers, loader } = await loading(offline(), {});
  expect(loader.state).toEqual({ data: undefined, error: undefined, loading: true });
  answers["GET /stats"] = 1;
  await vi.advanceTimersByTimeAsync(probeWait);
  expect(loader.state).toEqual({ data: 1, error: undefined, loading: false });
});

it("shows an error of gonn beside the last answer, until the next one", async () => {
  const { answers, loader } = await loading(1);
  answers["GET /stats"] = refusal("internal");
  await vi.advanceTimersByTimeAsync(10_000);
  expect(loader.state).toMatchObject({ data: 1, error: { code: "internal" } });
  answers["GET /stats"] = 2;
  await loader.reload();
  expect(loader.state).toEqual({ data: 2, error: undefined, loading: false });
});

it("never shows an older answer after a newer one", async () => {
  const waiting: ((value: number) => void)[] = [];
  const { loader } = await loading(() => new Promise((done) => waiting.push(done)));
  void loader.reload();
  await settled();
  waiting[1]!(2);
  await settled();
  waiting[0]!(1);
  await settled();
  expect(loader.state.data).toBe(2);
});

it("ends with the session", async () => {
  const { answers, app, asked } = await loading(1);
  answers["GET /stats"] = refusal("no_session");
  await vi.advanceTimersByTimeAsync(60_000);
  expect(app.state.phase).toBe("login");
  expect(asked).toHaveLength(2);
});

it("gives up earlier if the page wants that", async () => {
  const api = vi.fn<Caller>(async () => undefined);
  const app = new App({ api, address: { read: () => "", write: () => undefined, replace: () => undefined }, reload: () => undefined });
  new Loader<unknown>(app, "/stats", { timeout: 5_000 }).start();
  new Loader<unknown>(app, "/stats").start();
  expect(api.mock.calls.map(([, , sending]) => sending?.timeout)).toEqual([5_000, undefined]);
});
