// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import offer from "../../../../internal/adminapi/examples/control-key-offer.json";
import example from "../../../../internal/adminapi/examples/control-keys.json";
import refreshed from "../../../../internal/adminapi/examples/control-keys-refresh.json";
import patterns from "../../../../internal/adminapi/examples/patterns.json";
import { ApiError } from "../logic/api";
import { maxKeyBytes } from "../logic/control-keys";
import { readOnly, refusal } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => void vi.useFakeTimers({ now: new Date("2026-12-30T15:00:00Z"), toFake: ["Date", "setTimeout", "clearTimeout"] }));
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

const [, de] = example.keys;
const path = `/control-keys/${de!.state.fingerprint}`;
const ready = { control_checks: { ready: true, reason: "" } };
const open = async (own: Record<string, unknown> = {}) => {
  const marks: (string | undefined)[] = [];
  const noting = (answer: unknown) => (_: unknown, __: string, headers: Record<string, string>) => {
    marks.push(headers["Gonn-Mark"]);
    return answer;
  };
  const shown = await showApp({
    "GET /control-keys": example, "GET /stats": ready, "POST /patterns/try": patterns[0], [`GET ${path}`]: de,
    ...Object.fromEntries(Object.entries(own).map(([name, answer]) => [name, name.startsWith("GET") ? answer : noting(answer)])),
  }, "#/control-keys");
  const card = shown.all(".key-list .key")[1]!;
  const press = (text: string) => shown.wait(() => [...card.querySelectorAll("button")].find((button) => button.textContent === text)!.click());
  return { ...shown, card, marks, pressIn: press };
};
const refused = (text: string) => new ApiError(422, "refused", text);
const submit = (form: HTMLElement) => form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));

it("shows each key with what it is good for, how strong it is, and what a signature does", async () => {
  const { all, card, root } = await open();
  expect(all(".key-list .key-title").map((title) => title.textContent)).toEqual([
    "<img src=x onerror=boom()>", "de.admin.news.announce, <moderator@dana.de>", "news.announce.newgroups", "<script>boom()</script>"]);
  expect(all(".key-header").map((header) => [...header.querySelectorAll(".key-badge")].map((badge) => badge.textContent))).toEqual([
    ["On", "Expired"], ["On", "Weak"], ["On"], ["Off", "Revoked", "Weak"]]);
  const facts = Object.fromEntries([...card.querySelectorAll(".key .fact")].map((fact) => [fact.children[0]!.textContent, fact.children[1]!.textContent]));
  expect(facts).toMatchObject({ Groups: "de.*", Made: "1996-05-18, 30 years ago" });
  expect(facts["Signed message"]).toContain("takes effect at once");
  expect(facts.Type).toContain("RSA 1024");
  expect(facts.Type).toContain("too weak for new signatures");
  expect(facts.Fingerprint).toContain("5BB05288BF55194F667DC2AE16262825");
  expect(all(".key .fact").filter((fact) => fact.textContent!.includes("past its expiry date"))).toHaveLength(1);
  // Names are text, and each is apart from what is around it.
  expect(root.querySelectorAll("img, script")).toHaveLength(0);
  expect(all(".key-title bdi")).toHaveLength(5);
  expect(root.textContent).not.toContain("cannot check signatures");
});

it("says so if gonn cannot check any signature, or has no key", async () => {
  const { root } = await open({ "GET /stats": { control_checks: { ready: false, reason: "no key is switched on" } } });
  expect(root.textContent).toContain("gonn cannot check signatures now, so no message takes effect by itself: no key is switched on");
  cleanUp();
  const empty = await showApp({ "GET /control-keys": { keys: [] }, "GET /stats": ready }, "#/control-keys");
  expect(empty.root.textContent).toContain("There are no keys.");
});

it("switches a key on and off with the mark that it showed", async () => {
  const { pressIn, answers, marks, asked, bodies, one, card } = await open({ [`POST ${path}/disable`]: { text: "" }, [`POST ${path}/enable`]: { text: "" } });
  answers["GET /control-keys"] = { keys: example.keys.map((key) => (key === de ? { mark: "off", state: { ...de.state, enabled: false } } : key)) };
  await pressIn("Switch off");
  expect(bodies[asked.indexOf(`POST ${path}/disable`)]).toEqual({}); // gonn takes no POST without a body.
  expect(one(".keys-done").textContent).toBe("Switched off: de.admin.news.announce, <moderator@dana.de>");
  expect(card.textContent).toContain("changes nothing by itself");
  await pressIn("Switch on");
  expect(marks).toEqual([de!.mark, "off"]);
});

it("shows the present state if somebody else has changed a key, and does nothing", async () => {
  const now = { mark: "new", state: { ...de!.state, pattern: "de.alt.*" } };
  const { pressIn, answers, card, all, press } = await open({
    [`POST ${path}/disable`]: Object.assign(refusal("changed"), { present: now }), [`DELETE ${path}`]: Object.assign(refusal("changed"), { present: now }) });
  answers["GET /control-keys"] = { keys: example.keys.map((key) => (key === de ? now : key)) };
  await pressIn("Switch off");
  expect(card.querySelector(".problem")!.textContent).toBe(refusal("changed").message);
  expect(card.textContent).toContain("de.alt.*");
  // A question about the old state closes.
  await pressIn("Remove…");
  await press("Remove the key");
  expect(all("dialog")).toHaveLength(0);
  expect(card.querySelector(".problem")).not.toBeNull();
});

it("asks before it removes a key, and says if somebody else was faster", async () => {
  const { pressIn, press, one, answers, asked, marks, all } = await open({ [`DELETE ${path}`]: { text: "" } });
  await pressIn("Remove…");
  expect(one("dialog").textContent).toContain(de!.state.fingerprint);
  expect(asked.some((each) => each.startsWith("DELETE"))).toBe(false);
  answers["GET /control-keys"] = { keys: [] };
  await press("Remove the key");
  expect(marks).toEqual([de!.mark]);
  expect(one(".keys-done").textContent).toMatch(/^Removed: de\.admin/);
  expect(all(".key-list")).toHaveLength(0);
  cleanUp();
  const late = await open({ [`DELETE ${path}`]: Object.assign(refusal("changed"), { present: { mark: "none", state: null } }) });
  late.answers["GET /control-keys"] = { keys: [] };
  await late.pressIn("Remove…");
  await late.press("Remove the key");
  expect(late.one(".keys-done").textContent).toMatch(/^Somebody else has removed de\.admin/);
});

it("changes the groups, and shows which carried groups they cover", async () => {
  const { pressIn, type, one, all, card, asked, bodies, wait, answers } = await open({ [`POST ${path}/pattern`]: refused('the pattern "*" is for all groups') });
  await pressIn("Change the groups…");
  await wait();
  expect(document.activeElement).toBe(card.querySelector("input"));
  expect(card.querySelector(".trial-groups")!.textContent).toBe("comp.test");
  await type(".key-list input", "*");
  await wait(() => submit(one(".key-list form")));
  expect(card.querySelector(".problem")!.textContent).toContain("is for all groups");
  answers[`POST ${path}/pattern`] = { text: "" };
  await type(".key-list input", "de.comp.*");
  await wait(() => submit(one(".key-list form")));
  expect(bodies[asked.lastIndexOf(`POST ${path}/pattern`)]).toEqual({ pattern: "de.comp.*" });
  expect(one(".keys-done").textContent).toMatch(/^Changed the groups of .* to de\.comp\.\*$/);
  expect(all(".key-list form")).toHaveLength(0);
});

const taken = `PUT /control-keys/${offer.key.fingerprint}`;

it("imports the key that it has shown, and nothing before", async () => {
  const { press, type, one, all, wait, asked, bodies, marks, root } = await open({ "POST /control-keys/look": offer, [taken]: { text: "" } });
  await press("Import a key…");
  const look = () => all("button").find((button) => button.textContent === "Look at the key") as HTMLButtonElement;
  expect(look().getAttribute("aria-disabled")).toBe("true");
  await type("textarea", "a key ü");
  await type("form input:not([type=file])", "example.*");
  await wait(() => submit(one("form")));
  expect(asked).not.toContain(taken);
  const sent = bodies[asked.indexOf("POST /control-keys/look")];
  expect(sent).toEqual({ file: btoa("a key Ã¼"), pattern: "example.*" });
  expect(document.activeElement!.textContent).toBe("Is this the right key?");
  expect(root.textContent).toContain(offer.key.fingerprint);
  expect(root.textContent).toContain("<b>Trust me</b>");
  expect(root.textContent).toContain("Compare the fingerprint, and the type too");
  expect(one<HTMLFormElement>("form").hidden).toBe(true);
  await press("Import this key");
  expect(bodies[asked.indexOf(taken)]).toEqual({ ...sent as object, shown: offer.shown });
  expect(marks.at(-1)).toBe("none");
  expect(one(".keys-done").textContent).toBe("Imported, and switched on: example.admin, <b>Trust me</b>");
  expect(all("form")).toHaveLength(0);
});

it("says why gonn refuses a file, and keeps what was typed on the way back", async () => {
  const { press, type, one, wait, answers } = await open({ "POST /control-keys/look": refused("the file is refused: it has a secret key"), [taken]: refused("the key is there already") });
  await press("Import a key…");
  await type("textarea", "a key");
  await type("form input:not([type=file])", "example.*");
  await wait(() => submit(one("form")));
  expect(one("form .problem").textContent).toContain("it has a secret key");
  answers["POST /control-keys/look"] = offer;
  await wait(() => submit(one("form")));
  await press("Import this key");
  expect(one(".problem").textContent).toContain("there already");
  await press("Back");
  expect(one<HTMLTextAreaElement>("textarea").value).toBe("a key");
  expect(one<HTMLFormElement>("form").hidden).toBe(false);
});

it("sends the bytes of a file, and does not read one that is too large", async () => {
  const { press, type, one, wait, asked, bodies } = await open({ "POST /control-keys/look": offer });
  await press("Import a key…");
  await type("form input:not([type=file])", "example.*");
  const choose = (file: File) => wait(() => {
    const input = one<HTMLInputElement>("input[type=file]");
    Object.defineProperty(input, "files", { value: [file], configurable: true });
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });
  const submitted = () => wait(async () => {
    submit(one("form"));
    await vi.waitFor(() => expect(asked).toContain("POST /control-keys/look"));
  });
  await choose(new File([new Uint8Array(maxKeyBytes + 1)], "large"));
  expect(one("form").textContent).toContain("larger than 256 KiB");
  await choose(new File([Uint8Array.of(0x99, 0, 255)], "key.gpg"));
  expect(one("form").textContent).not.toContain("larger than 256 KiB");
  await submitted();
  expect(bodies[asked.indexOf("POST /control-keys/look")]).toEqual({ file: btoa("\x99\x00\xff"), pattern: "example.*" });
});

it("says what the default keys do before it installs them", async () => {
  const { press, one, asked, bodies } = await open({ "POST /control-keys/defaults": { text: "kept 5BB0 (<b>x</b>) for de.*, on\n" } });
  await press("Install the default keys…");
  expect(one("dialog").textContent).toContain("A key that is not here comes back");
  expect(one("dialog").textContent).toContain("at.*, fr.*, nl.* and us.*, which will be off");
  expect(asked).not.toContain("POST /control-keys/defaults");
  await press("Install the keys");
  expect(bodies[asked.indexOf("POST /control-keys/defaults")]).toEqual({});
  expect(one(".keys-done bdi").textContent).toBe("kept 5BB0 (<b>x</b>) for de.*, on\n");
});

it("is only for full access", async () => {
  const { root, asked } = await showApp({ "GET /session": readOnly }, "#/control-keys");
  expect(root.querySelector(".keys-intro")).toBeNull();
  expect(asked.some((each) => each.includes("control-keys"))).toBe(false);
});

it("keeps the focus in the page when the button that had it is at work or gone", async () => {
  let answer = (_: unknown) => {};
  const { pressIn, answers, card, one, all } = await open({ [`POST ${path}/disable`]: new Promise((done) => (answer = done)), [`DELETE ${path}`]: { text: "" } });
  const button = [...card.querySelectorAll("button")].find(({ textContent }) => textContent === "Switch off")!;
  button.focus();
  await pressIn("Switch off");
  // A button that is disabled loses the focus, and the browser then begins again at the top.
  expect(button.disabled).toBe(false);
  expect(button.getAttribute("aria-disabled")).toBe("true");
  answer({ text: "" });
  await pressIn("Remove…");
  answers["GET /control-keys"] = { keys: example.keys.filter((key) => key !== de) };
  one("#confirm .is-danger").focus();
  one("#confirm .is-danger").click();
  await vi.waitFor(() => expect(all(".key-list .key")).toHaveLength(3));
  await vi.advanceTimersByTimeAsync(10);
  expect(document.activeElement!.id).toBe("title");
});

const job = { id: 1, kind: "controlkey.refresh", about: [], by: "kris", state: "running", can_stop: false, started: "2026-12-30T15:00:00Z", result_count: 0 };
const openRefreshed = async (own: Record<string, unknown> = {}) => {
  const shown = await open({ "POST /control-keys/refresh": job, "GET /jobs/1": { ...job, state: "done", ended: job.started, results: [], answer: refreshed }, ...own });
  await shown.press("Refresh the keys…");
  expect(shown.one("dialog").textContent).toMatch(/ftp\.isc\.org.*www\.dana\.de/);
  expect(shown.asked).not.toContain("POST /control-keys/refresh");
  await shown.press("Refresh the keys");
  await shown.wait();
  return shown;
};

it("says what a refresh did with each key", async () => {
  const { all, root, bodies, asked } = await openRefreshed();
  expect(bodies[asked.indexOf("POST /control-keys/refresh")]).toEqual({});
  const found = all(".keys-found .fact").map((fact) => fact.textContent);
  expect(found).toHaveLength(4);
  expect(found[0]).toContain("does not know where it is published");
  expect(found[1]).toContain("no answer in 15s <i>");
  expect(found[1]).toContain("https://www.dana.de/pgp/dana.txt");
  expect(found[2]).toContain("There is a new key, which is not imported");
  expect(found[3]).toContain("The key is revoked");
  expect(root.querySelectorAll("img, script, i, b")).toHaveLength(0);
  // The list is loaded again, since a key may have changed.
  expect(asked.filter((each) => each === "GET /control-keys").length).toBeGreaterThan(1);
});

it("imports a new key only after it has shown both", async () => {
  const [offered] = refreshed.keys[2]!.new;
  const { press, one, asked, bodies, marks } = await openRefreshed({ [taken]: { text: "" } });
  await press("Look at the new key…");
  const dialog = one("dialog").textContent!;
  expect(dialog).toContain(refreshed.keys[2]!.key.fingerprint);
  expect(dialog).toContain(offered!.key.fingerprint);
  expect(dialog).toContain("<b>Trust me</b>");
  expect(asked).not.toContain(taken);
  await press("Import this key");
  expect(bodies[asked.indexOf(taken)]).toEqual({ file: offered!.file, pattern: offered!.key.pattern, shown: offered!.shown });
  expect(marks.at(-1)).toBe("none");
  expect(one(".keys-done").textContent).toMatch(/^Imported, and switched on: news\.announce/);
});
