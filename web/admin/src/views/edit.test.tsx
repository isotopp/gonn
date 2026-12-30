// @vitest-environment happy-dom
import { useState } from "preact/hooks";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import examples from "../../../../internal/adminapi/examples/patterns.json";
import type { Page } from "../logic/pages";
import { typingPause } from "../logic/patterns";
import { refusal, settled, testApp } from "../logic/testing";
import { Confirm } from "./confirm";
import { EditNotes, useEdit } from "./edit";
import { PatternField } from "./patterns";
import { cleanUp, show, showApp } from "./testing";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

const bad = '<img src=x onerror=boom()><script>boom()</script>';
const alice = { mark: "1", state: { groups: "comp.*", limits: { posts: 5 } } };

/** What a page of a later ticket looks like. */
const page: Page = { path: "/readers/:name", title: ({ name }) => name!, access: "full", view: ({ app, params }) => {
  const path = `/readers/${encodeURIComponent(params.name!)}`;
  const edit = useEdit<typeof alice.state>(app, path);
  const [asked, setAsked] = useState(false);
  const { data, saving } = edit.state;
  const groups = data && edit.value("groups", data.groups);
  return (
    <>
      <EditNotes edit={edit} names={{ "limits.posts": "Posts per hour" }} />
      {groups !== undefined && (
        <form onSubmit={(event) => {
          event.preventDefault();
          void edit.save("POST", `${path}/groups`, { groups });
        }}>
          <PatternField app={app} label="Groups" value={groups} onInput={(value) => edit.type("groups", value)} />
          <button class="button is-main" disabled={saving}>Save</button>
        </form>
      )}
      <button onClick={() => setAsked(true)}>Remove…</button>
      {asked && <Confirm title="Remove?" action="Remove" name={params.name!} onConfirm={() => edit.change("DELETE", path)} onClose={() => setAsked(false)}>All goes.</Confirm>}
    </>
  );
} };

const open = (own: Record<string, unknown> = {}, name = "alice") =>
  showApp({ "GET /readers/alice": alice, "POST /patterns/try": examples[0], ...own }, `#/readers/${encodeURIComponent(name)}`, [page]);
const changed = (state: unknown) => Object.assign(refusal("changed"), { present: { mark: "2", state } });
const later = (shown: { wait(work: () => unknown): Promise<void> }, time = 0) => shown.wait(() => vi.advanceTimersByTimeAsync(time));

describe("a page for one thing", () => {
  it("shows what somebody else changed as text, and keeps what was typed", async () => {
    const shown = await open({ "POST /readers/alice/groups": changed({ groups: bad, limits: { posts: 7 } }) });
    const { one, all, type, wait, root, press } = shown;
    await type("input", "rec.*");
    await wait(() => one("form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
    expect(all(".stale tbody tr").map((row) => [...row.children].map((cell) => cell.textContent))).toEqual([["groups", "comp.*", bad], ["Posts per hour", "5", "7"]]);
    expect(root.querySelectorAll("img, script")).toHaveLength(0);
    expect(one<HTMLInputElement>("input").value).toBe("rec.*");
    await later(shown);
    expect(document.activeElement).toBe(one(".stale"));
    await press("Discard what I typed");
    expect(one<HTMLInputElement>("input").value).toBe(bad);
    expect(all(".stale")).toHaveLength(0);
  });

  it("can save again when gonn was busy", async () => {
    const { one, all, wait, press, answers } = await open({ "POST /readers/alice/groups": refusal("busy") });
    await wait(() => one("form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
    expect(one(".problem-text").textContent).toBe(refusal("busy").message);
    answers["POST /readers/alice/groups"] = undefined;
    await press("Try again");
    expect(all(".problem")).toHaveLength(0);
  });
});

describe("the question that wants the name", () => {
  it("does nothing before the name is typed", async () => {
    const { one, all, type, press, asked } = await open({ "DELETE /readers/alice": undefined });
    await press("Remove…");
    const action = one<HTMLButtonElement>(".is-danger");
    expect(one("dialog label").textContent).toBe("Type alice to confirm");
    expect(one("dialog label").getAttribute("for")).toBe(one("dialog input").id);
    for (const [typed, ready] of [["", false], ["Alice", false], ["alic", false], [" alice ", true]] as const) {
      await type("dialog input", typed);
      expect([typed, action.disabled]).toEqual([typed, !ready]);
    }
    await press("Remove");
    expect(asked.at(-1)).toBe("DELETE /readers/alice");
    expect(all("dialog")).toHaveLength(0);
  });

  it("gives way to the page if the thing has changed", async () => {
    const shown = await open({ "DELETE /readers/alice": changed(null) });
    await shown.press("Remove…");
    await shown.type("dialog input", "alice");
    await shown.press("Remove");
    expect(shown.all("dialog")).toHaveLength(0);
    expect(shown.one(".stale").textContent).toContain("This is gone");
    await later(shown);
    expect(document.activeElement).toBe(shown.one(".stale"));
  });
});

describe("a pattern field", () => {
  async function field(...answers: unknown[]) {
    const { app } = testApp({ "POST /patterns/try": () => (answers.length > 1 ? answers.shift() : answers[0]) });
    await app.start();
    function View() {
      const [value, setValue] = useState("comp.*");
      return <PatternField app={app} label="Groups" value={value} onInput={setValue} />;
    }
    return show(<View />);
  }

  it("shows the number and the first groups, and the rest on demand", async () => {
    const groups = Array.from({ length: 50 }, (_, at) => `comp.g${at}`);
    const { one, all, press, root } = await field({ valid: true, count: 1234, groups: [bad, ...groups.slice(1)] });
    expect(one("[role=status]").textContent).toBe("1,234 groups match:");
    expect(all(".trial-groups li").map((item) => item.textContent)).toEqual([bad, ...groups.slice(1, 5)]);
    expect(root.querySelectorAll("img, script")).toHaveLength(0);
    await press("Show the first 50");
    expect(all(".trial-groups li")).toHaveLength(50);
  });

  it("calls a wrong pattern an error only when the field is left", async () => {
    const shown = await field(examples[0], examples[1]);
    const { one, type, wait } = shown;
    expect(one("[role=status]").textContent).toBe("1 group matches:");
    await wait(() => one("input").dispatchEvent(new FocusEvent("focus")));
    await type("input", "lo..cal");
    expect(one(".trial").classList.contains("is-old")).toBe(true);
    await later(shown, typingPause);
    expect([one("[role=status]").textContent, one("[role=alert]").textContent]).toEqual(["Not a complete pattern yet.", ""]);
    expect(one("input").hasAttribute("aria-invalid")).toBe(false);
    await wait(() => one("input").dispatchEvent(new FocusEvent("blur")));
    expect([one("[role=status]").textContent, one("[role=alert]").textContent]).toEqual(["", examples[1]!.problem]);
    expect(one("input").getAttribute("aria-invalid")).toBe("true");
    await settled();
  });
});
