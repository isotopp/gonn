import { describe, expect, it, vi } from "vitest";
import { probeWait } from "./app";
import { differences, Edit } from "./edit";
import { full, offline, readOnly, refusal, settled, testApp } from "./testing";

interface Reader { readonly groups: string; readonly enabled: boolean }
const path = "/readers/alice";
const old = { mark: "1", state: { groups: "comp.*", enabled: true } };
const other = { mark: "2", state: { groups: "sci.*", enabled: false } };

function changed(present: unknown) {
  const error = refusal("changed");
  return Object.assign(error, { present });
}

/** A gonn with one reader, and a form for it. `sent` has the mark of each change. */
async function editing(own: Record<string, unknown> = {}) {
  const sent: string[] = [];
  const test = testApp({ [`GET ${path}`]: old, ...own });
  const saves = (answer: unknown) => {
    test.answers[`POST ${path}/groups`] = (_: unknown, __: string, headers: Record<string, string>) => {
      sent.push(headers["Gonn-Mark"]!);
      return answer;
    };
  };
  saves(undefined);
  await test.app.start();
  const edit = new Edit<Reader>(test.app, path);
  edit.start();
  await settled();
  const save = () => edit.save("POST", `${path}/groups`, { groups: edit.value("groups", "") });
  return { ...test, edit, sent, saves, save };
}

describe("a form", () => {
  it("sends the mark of what it shows, and then shows what gonn has", async () => {
    const { edit, answers, sent, save, bodies, asked } = await editing();
    expect(edit.state).toMatchObject({ data: old.state, loading: false, stale: undefined });
    expect(edit.value("groups", old.state.groups)).toBe("comp.*");
    edit.type("groups", "sci.*");
    answers[`GET ${path}`] = other;
    asked.length = bodies.length = 0;
    expect(await save()).toBe(true);
    expect([asked, bodies[0]]).toEqual([[`POST ${path}/groups`, `GET ${path}`], { groups: "sci.*" }]);
    expect(edit.state).toMatchObject({ data: other.state, stale: undefined, saving: false, error: undefined });
    expect(edit.isTyped).toBe(false);
    await save();
    expect(sent).toEqual(["1", "2"]);
  });

  it("shows what somebody else changed, keeps what was typed, and goes on with the new mark", async () => {
    const { edit, sent, saves, save } = await editing();
    edit.type("groups", "rec.*");
    saves(changed(other));
    expect(await save()).toBe(false);
    expect(edit.state).toMatchObject({ data: other.state, stale: { before: old.state, now: other.state }, error: undefined });
    expect([edit.value("groups", "sci.*"), edit.value("enabled", false)]).toEqual(["rec.*", false]);
    saves(undefined);
    expect(await save()).toBe(true);
    expect(sent).toEqual(["1", "2"]);
    expect(edit.state.stale).toBeUndefined();
  });

  it("stays with what was typed when the thing is gone, and can be cleared", async () => {
    const { edit, saves, save } = await editing();
    edit.type("groups", "rec.*");
    saves(changed({ mark: "none", state: null }));
    await save();
    expect(edit.state).toMatchObject({ data: old.state, stale: { before: old.state, now: null } });
    edit.discard();
    expect([edit.value("groups", "comp.*"), edit.state.stale]).toEqual(["comp.*", undefined]);
  });

  it("offers to send it again only if gonn was busy", async () => {
    const { edit, sent, saves, save } = await editing();
    edit.type("groups", "rec.*");
    saves(refusal("still_running"));
    await save();
    expect([edit.state.error, edit.retry]).toEqual([refusal("still_running"), undefined]);
    saves(refusal("busy"));
    await save();
    expect(edit.state.error).toEqual(refusal("busy"));
    saves(undefined);
    edit.retry!();
    await settled();
    expect(edit.state.error).toBeUndefined();
    expect(sent).toHaveLength(3);
    saves(refusal("busy"));
    await save();
    saves(changed(other));
    await edit.change("POST", `${path}/groups`);
    expect([edit.state.error, edit.retry]).toEqual([undefined, undefined]);
  });

  it("saves some of its fields, and keeps the others and what was typed meanwhile", async () => {
    const { edit, answers } = await editing();
    let finish!: () => void;
    answers["POST /limits"] = () => new Promise<void>((done) => (finish = done));
    edit.type("groups", "rec.*");
    edit.type("posts", "5");
    edit.type("moderated", "6");
    const saving = edit.save("POST", "/limits", {}, ["posts", "moderated"]);
    await settled();
    edit.type("moderated", "7");
    finish();
    await saving;
    expect([edit.value("groups", ""), edit.value("posts", ""), edit.value("moderated", "")]).toEqual(["rec.*", "", "7"]);
  });

  it("for a new thing never takes the place of one that is there", async () => {
    const { app, answers } = await editing();
    const marks: string[] = [];
    answers["POST /readers/bob"] = (_: unknown, __: string, headers: Record<string, string>) => {
      marks.push(headers["Gonn-Mark"]!);
      return changed(other);
    };
    const edit = new Edit<Reader>(app, "/readers", true);
    edit.start();
    edit.type("name", "bob");
    await edit.save("POST", "/readers/bob");
    await edit.save("POST", "/readers/bob");
    expect(marks).toEqual(["none", "none"]);
    expect(edit.state).toMatchObject({ data: undefined, stale: { before: null, now: other.state } });
  });

  it("for a new thing forgets that there was one already as soon as another name is tried", async () => {
    const { app, answers } = await editing({ "POST /readers/bob": changed(other), "POST /readers/carl": refusal("refused") });
    const edit = new Edit<Reader>(app, "/readers", true);
    edit.start();
    expect(await edit.change("POST", "/readers/bob")).toBe(false);
    expect(edit.state.stale).toEqual({ before: null, now: other.state });
    await expect(edit.change("POST", "/readers/carl")).rejects.toEqual(refusal("refused"));
    expect(edit.state.stale).toBeUndefined();
    answers["POST /readers/carl"] = changed(other);
    expect(await edit.change("POST", "/readers/carl")).toBe(false);
    expect(edit.state.stale).toEqual({ before: null, now: other.state });
  });

  it("throws for a dialog what is no change by somebody else", async () => {
    const { edit, answers, asked } = await editing({ [`DELETE ${path}`]: refusal("refused") });
    await expect(edit.change("DELETE", path)).rejects.toEqual(refusal("refused"));
    answers[`DELETE ${path}`] = changed(other);
    expect(await edit.change("DELETE", path)).toBe(false);
    answers[`DELETE ${path}`] = undefined;
    expect(await edit.change("DELETE", path)).toBe(true);
    expect(asked.at(-1)).toBe(`DELETE ${path}`); // What is gone is not loaded again.
  });
});

describe("what was typed when the session ended", () => {
  async function ended() {
    const test = await editing({ "POST /session": full });
    test.edit.type("groups", "rec.*");
    test.edit.type("new password", "s3cret");
    test.answers["GET /session"] = refusal("no_session");
    await test.app.check();
    test.edit.stop();
    return test;
  }
  const again = async ({ app }: Awaited<ReturnType<typeof ended>>) => {
    const edit = new Edit<Reader>(app, path);
    edit.start();
    await settled();
    return edit;
  };

  it("is there again after the login, without a password", async () => {
    const test = await ended();
    expect(JSON.stringify([...test.app.kept])).not.toContain("s3cret");
    await test.app.login("kris", "x");
    const edit = await again(test);
    expect([edit.value("groups", ""), edit.value("new password", ""), edit.state.stale]).toEqual(["rec.*", "", undefined]);
    expect(test.app.kept.size).toBe(0);
  });

  it("comes with what somebody else changed until then", async () => {
    const test = await ended();
    test.answers[`GET ${path}`] = other;
    await test.app.login("kris", "x");
    const edit = await again(test);
    expect(edit.value("groups", "")).toBe("rec.*");
    expect(edit.state).toMatchObject({ data: other.state, stale: { before: old.state, now: other.state } });
  });

  it("is not for another account", async () => {
    const test = await ended();
    test.answers["POST /session"] = readOnly;
    await test.app.login("zoe", "x");
    expect(test.app.kept.size).toBe(0);
  });

  it("goes when the user leaves the page or logs out", async () => {
    const one = await editing();
    one.edit.type("groups", "rec.*");
    one.edit.stop();
    expect(one.app.kept.size).toBe(0);
    const two = await editing();
    two.edit.type("groups", "rec.*");
    await two.app.logout();
    two.edit.stop();
    expect(two.app.kept.size).toBe(0);
  });
});

it("a form whose thing did not load gets it when gonn is back", async () => {
  vi.useFakeTimers();
  try {
    const { edit, answers } = await editing({ [`GET ${path}`]: offline() });
    expect(edit.state).toMatchObject({ data: undefined, loading: true });
    answers[`GET ${path}`] = old;
    await vi.advanceTimersByTimeAsync(2 * probeWait);
    expect(edit.state).toMatchObject({ data: old.state, loading: false });
  } finally {
    vi.useRealTimers();
  }
});

it("two states differ in their fields, also inside others", () => {
  expect(differences(
    { same: 1, groups: "a.*", limits: { posts: 1, moderated: 2 }, names: ["a", "b"], enabled: true, note: null },
    { same: 1, groups: "b.*", limits: { posts: 1, moderated: 0 }, names: ["a"], enabled: false, extra: [{ x: 1 }] },
  )).toEqual([
    { field: "groups", before: "a.*", now: "b.*" },
    { field: "limits.moderated", before: "2", now: "0" },
    { field: "names", before: "a, b", now: "a" },
    { field: "enabled", before: "yes", now: "no" },
    { field: "extra", before: "", now: '{"x":1}' },
  ]);
  expect(differences(null, { groups: "a.*" })).toEqual([{ field: "groups", before: "", now: "a.*" }]);
  // Of a long text, only what is different.
  const text = (now: string) => differences({ text: "a\nb\nb\nc\n" }, { text: now }).map(({ before, now }) => [before, now]);
  expect(text("a\nx\ny\nb\nc\n")).toEqual([["b", "x\ny"]]);
  expect(text("a\nb\nb\nb\nc\n")).toEqual([["", "b"]]);
  expect(text("a\nb\nb\n")).toEqual([["c", ""]]);
});
