import { expect, it } from "vitest";
import { fakeSite, key, offline, settled, testApp } from "./testing";

async function site(settings = {}, hash = "#/group/a") {
  const test = testApp({ ...fakeSite({ a: [1, 1], b: [1] }).site, settings: async () => settings }, hash);
  await test.app.start();
  await settled();
  const press = async (...names: string[]) => {
    for (const name of names) {
      test.app.press(key(name), "page");
      await settled();
    }
  };
  const saved = () => test.api.saveSettings.mock.calls.map(([changes]) => changes);
  return { ...test, press, saved };
}

it("goes on with what the reader does, and ends in the next group", async () => {
  const { app, press, saved } = await site();
  expect(app.intro).toBe(0);
  await press("a");
  expect(app.intro).toBe(1);
  await press(" ");
  expect([app.screen, app.intro, saved()]).toEqual(["article", 2, []]);
  await press(" ");
  expect([app.state.visit?.menu.group, app.intro, saved()]).toEqual(["b", undefined, [{ "seen-intro": true }]]);
});

it("goes on and ends with its button, and marks nothing", async () => {
  const { app, api, saved } = await site();
  app.nextStep();
  app.nextStep();
  expect([app.intro, saved()]).toEqual([2, []]);
  app.nextStep();
  expect([app.intro, saved(), api.marks.mock.calls]).toEqual([undefined, [{ "seen-intro": true }], []]);
});

it("can be skipped, and does not come again", async () => {
  const { app, saved } = await site();
  app.skipIntro();
  expect([app.intro, saved()]).toEqual([undefined, [{ "seen-intro": true }]]);
  expect((await site({ "seen-intro": true })).app.intro).toBeUndefined();
});

it("shows only in a menu and while reading, and comes again from the help", async () => {
  const { app } = await site({ "seen-intro": true }, "#/");
  app.run("intro");
  expect([app.intro, app.state.message?.text]).toEqual([undefined, "The three steps show in the next group that you open."]);
  app.go({ screen: "group", group: "a" });
  await settled();
  expect(app.intro).toBe(0);
});

it("skipped without a connection, it stays away, and gonn hears of it later", async () => {
  const { app, api, saved } = await site();
  api.saveSettings.mockRejectedValueOnce(offline());
  app.skipIntro();
  await settled();
  expect(app.intro).toBeUndefined();
  app.tryAgain();
  await settled();
  expect(saved()).toEqual([{ "seen-intro": true }, { "seen-intro": true }]);
});

it("another user has an introduction of his own", async () => {
  const { app, api } = await site();
  app.skipIntro();
  await app.logout();
  api.login.mockResolvedValueOnce({ username: "bob", postIdentity: null, motd: null });
  await app.login("bob", "x");
  app.go({ screen: "group", group: "a" });
  await settled();
  expect(app.intro).toBe(0);
});

it("shown again, it begins with the first step whatever is selected", async () => {
  const { app, press } = await site({ "seen-intro": true });
  await press("a");
  app.run("intro");
  app.setCaps(true);
  expect(app.intro).toBe(0);
  await press("b");
  expect(app.intro).toBe(1);
});
