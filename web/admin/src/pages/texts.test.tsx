// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import refusedAnswer from "../../../../internal/adminapi/examples/moderators-refused.json";
import list from "../../../../internal/adminapi/examples/moderators.json";
import motd from "../../../../internal/adminapi/examples/motd.json";
import { ApiError } from "../logic/api";
import { typingPause } from "../logic/patterns";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => void vi.useFakeTimers({ now: new Date("2026-12-30T15:00:00Z"), toFake: ["Date", "setTimeout", "clearTimeout"] }));
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

const refusal = (text: string, line?: number) => new ApiError(422, "refused", text, 0, undefined, line);
const [group, area] = ["input:not([type=email])", "textarea"];
const save = (shown: Awaited<ReturnType<typeof showApp>>) => shown.wait(() => shown.one(".text-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
const later = (shown: Awaited<ReturnType<typeof showApp>>) => shown.wait(() => vi.advanceTimersByTime(typingPause));

it("goes to the line for which gonn refuses the list, and says why until something else is typed", async () => {
  const shown = await showApp({ "GET /moderators": list, "PUT /moderators": refusal(refusedAnswer.error.text, refusedAnswer.line) }, "#/moderators");
  const { one, type, all, asked, bodies } = shown;
  const field = one<HTMLTextAreaElement>(area);
  expect(field.value).toBe(list.state.text);
  expect(one(".lines-numbers").textContent).toBe("1\n2\n3\n4");
  await type(area, "# ours\nno colon\n*:a@example.net");
  await save(shown);
  expect(bodies[asked.indexOf("PUT /moderators")]).toEqual({ text: "# ours\nno colon\n*:a@example.net" });
  expect(one(".text-form .form-error").textContent).toBe("line 2 of the moderators list: want <patterns>:<address>");
  expect(one(".lines-wrong").textContent).toBe("2");
  expect(one(".lines-numbers").textContent).toBe("1\n2\n3");
  expect(document.activeElement).toBe(field);
  expect(field.value.slice(field.selectionStart, field.selectionEnd)).toBe("no colon");
  expect(all(".problem")).toHaveLength(0);
  await type(area, "# ours\n");
  expect(one(".text-form .form-error").textContent).toBe("");
  expect(all(".lines-wrong")).toHaveLength(0);
});

it("saves with the mark of what it showed, and shows only the lines that somebody else changed", async () => {
  const marks: (string | undefined)[] = [];
  const present = { mark: "new", state: { ...list.state, text: list.state.text.replace("news@", "<b>mona</b>@") } };
  const answers: unknown[] = [new ApiError(409, "changed", "", 0, present), { text: "" }];
  const shown = await showApp({
    "GET /moderators": list,
    "PUT /moderators": (_: unknown, __: string, headers: Record<string, string>) => {
      marks.push(headers["Gonn-Mark"]);
      return answers.shift();
    },
  }, "#/moderators");
  const { one, type, all, root } = shown;
  await type(area, "*:a@example.net\n");
  await save(shown);
  expect(all(".stale td, .stale th").map((cell) => cell.textContent)).toEqual(expect.arrayContaining(["Text", "local.*:news@example.net", "local.*:<b>mona</b>@example.net"]));
  expect(root.querySelector(".stale b")).toBeNull();
  expect(one<HTMLTextAreaElement>(area).value).toBe("*:a@example.net\n");
  shown.answers["GET /moderators"] = { mark: "mine", state: { set: true, text: "*:a@example.net\n", unloaded: false } };
  await save(shown);
  expect(marks).toEqual([list.mark, "new"]);
  expect(all(".stale")).toHaveLength(0);
  expect(one(".text-form [role=status]").textContent).toBe("Saved. It holds for the next post.");
});

it("says so when the file was changed by hand and gonn has not read it", async () => {
  const { one } = await showApp({ "GET /moderators": { mark: "x", state: { ...list.state, unloaded: true } } }, "#/moderators");
  expect(one(".text-unread").textContent).toContain("Until you reload the files");
  expect(one(".text-unread a").getAttribute("href")).toBe("#/settings");
});

it("gives the address of a group by the list in use, and by what is typed", async () => {
  const shown = await showApp({
    "GET /moderators": list,
    "POST /moderators/address": ({ text }: { text?: string }) => (text === undefined ? { text: "news@example.net\n" } : refusal("no line of the moderators list matches local.a")),
  }, "#/moderators");
  const { type, all, bodies, asked } = shown;
  const facts = () => all(".text-part .fact").map((fact) => [...fact.children].map((part) => part.textContent));
  await type(group, " local.a ");
  expect(asked.filter((each) => each.includes("address"))).toHaveLength(0);
  await later(shown);
  expect(facts()).toEqual([["With the list in use", "news@example.net"]]);
  expect(bodies.at(-1)).toEqual({ group: "local.a" });
  await type(area, "# none\n");
  await later(shown);
  expect(facts()).toEqual([["With the list in use", "news@example.net"], ["With what you typed", "no line of the moderators list matches local.a"]]);
  expect(bodies.at(-1)).toEqual({ group: "local.a", text: "# none\n" });
});

it("checks the mail server as a job, and shows the step that failed", async () => {
  const job = { id: 1, kind: "mail.check", about: [], by: "kris", state: "running", can_stop: false, started: "2026-12-30T15:00:00Z", result_count: 0 };
  const shown = await showApp({
    "GET /moderators": list, "POST /mail/check": job,
    "GET /jobs/1": { ...job, state: "failed", ended: "2026-12-30T15:00:01Z", results: [], failure: { code: "refused", text: "log in to the mail server: the server replied 535 5.7.8" } },
  }, "#/moderators");
  await shown.type("input[type=email]", "operator@example.net");
  await shown.press("Check the mail server");
  expect(shown.bodies[shown.asked.indexOf("POST /mail/check")]).toEqual({ to: "operator@example.net" });
  expect(shown.one(".job").textContent).toContain("log in to the mail server: the server replied 535 5.7.8");
});

it("shows the message of the day as readers see it, while it is typed", async () => {
  const shown = await showApp({ "GET /motd": motd }, "#/message");
  const { one, type, all, root } = shown;
  expect(one(".text-part .notice bdi").textContent).toBe(motd.state.text.trim());
  expect(root.querySelector(".notice b")).toBeNull();
  await type(area, "\n\n  Back at\n  eight.\n\n");
  expect(one(".text-part .notice bdi").textContent).toBe("Back at\n  eight.");
  expect(one(".text-part .text-title").textContent).toBe("As readers will see it");
  await type(area, " \n");
  expect(all(".text-part .notice")).toHaveLength(0);
  await save(shown);
  expect(shown.asked).not.toContain("PUT /motd");
  expect(one(".text-form .form-error").textContent).toBe("There is nothing in it.");
  await shown.press("Discard what I typed");
  expect(one<HTMLTextAreaElement>(area).value).toBe(motd.state.text);
});

it("removes a text after a question", async () => {
  const shown = await showApp({ "GET /motd": motd, "POST /motd/clear": { text: "" } }, "#/message");
  await shown.press("Remove the message…");
  shown.answers["GET /motd"] = { mark: "none now", state: { set: false, text: "", unloaded: false } };
  await shown.wait(() => shown.one("#confirm .is-danger").click());
  expect(shown.bodies[shown.asked.indexOf("POST /motd/clear")]).toEqual({});
  expect(shown.root.textContent).toContain("There is no message at present.");
  expect(shown.all(".stale")).toHaveLength(0);
  expect(shown.one(".text-form [role=status]").textContent).toBe("Removed. Readers see no message.");
});
