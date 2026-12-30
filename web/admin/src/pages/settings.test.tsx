// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import connected from "../../../../internal/adminapi/examples/connected.json";
import example from "../../../../internal/adminapi/examples/settings.json";
import { ApiError } from "../logic/api";
import type { Setting } from "../logic/settings";
import { offline, readOnly, refusal } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => void vi.stubGlobal("location", new URL("https://news.example.net:8443/admin/v1/")));
afterEach(() => {
  cleanUp();
  vi.unstubAllGlobals();
});

type Change = Partial<Setting>;
/** gonn with the settings of the example, some of them changed. A PUT changes them again. */
function gonn(changes: Record<string, Change> = {}, more: object = {}) {
  const now = structuredClone(example.settings) as { mark: string; state: Setting }[];
  const find = (key: string) => now.find(({ state }) => state.key === key)!;
  const alter = (key: string, change: Change) => {
    const one = find(key);
    Object.assign(one, { mark: `${one.mark}+`, state: { ...one.state, ...change } });
  };
  Object.entries(changes).forEach(([key, change]) => alter(key, change));
  const paths = example.paths.map((path) => ({ ...path, waiting: undefined }));
  const answers: Record<string, unknown> = { "GET /settings": () => ({ settings: structuredClone(now), paths, ...more }), "GET /connected": connected };
  for (const { state: { key } } of now) {
    answers[`GET /settings/${key}`] = () => structuredClone(find(key));
    answers[`PUT /settings/${key}`] = ({ value }: { value: string }, _path: string, headers: Record<string, string>) => {
      if (headers["Gonn-Mark"] !== find(key).mark) {
        throw new ApiError(409, "changed", "", 0, structuredClone(find(key)));
      }
      alter(key, { value });
      return { text: "" };
    };
  }
  return { answers, alter };
}
/** Shows the page, with the form that the address names. */
async function start(answers: Record<string, unknown>, hash: string) {
  const page = await showApp(answers, `#/settings${hash}`);
  await page.wait(); // For the form, which asks after the list is there.
  return page;
}
const open = (hash = "", changes = {}, more = {}, own: Record<string, unknown> = {}) => start({ ...gonn(changes, more).answers, ...own }, hash);
const line = (key: string) => `[data-key="${key}"]`;
const said = (element: HTMLElement) => element.textContent!.replace(/\s+/g, " ");

it("shows each setting in its section, with value, source and description, and a link to the reference", async () => {
  const { all, one } = await open();
  expect(all(".setting")).toHaveLength(example.settings.length + example.paths.length);
  expect(all(".settings-title").map((title) => title.textContent)).toEqual(
    ["Site", "NNTP listeners", "Reader mode", "Web service", "Search", "Metrics", "Articles", "TLS", "Login", "Mail", "Resources", "Paths"]);
  expect((all(".settings-header a") as HTMLAnchorElement[])[1]!.getAttribute("href")).toBe("/handbooks/operator/reference/site-yaml#nntp-listeners");
  expect(said(one(line("web.login-wait")))).toMatch(/^web\.login-wait.+20 secondsthe defaultChange web\.login-wait$/);
  expect(said(one(line("nntp.starttls")))).toContain("0.0.0.0:119from site.yaml; the default is 127.0.0.1:1119");
  expect(said(one(line("metrics.token-file")))).toContain("set, not shown");
});

it("says what a flag or a variable does, what waits, and how to change what the web may not", async () => {
  const { one } = await open();
  expect(said(one(line("login.deadline")))).toContain("--login.deadline gives this value when gonn starts.");
  expect(said(one(line("articles.max-bytes")))).toMatch(/GONN_ARTICLES_MAX_BYTES gives.*site\.yaml has 300000 bytes\. It counts once gonn starts without GONN_ARTICLES_MAX_BYTES\./);
  expect(said(one(line("sync.interval")))).toMatch(/site\.yaml has 3 seconds\. It takes effect when gonn starts again\.Change it in site\.yaml and start gonn again\.$/);
  expect(said(one(line("mail.server")))).toContain("Change it with gonn config set mail.server … It cannot be changed here: it decides where, or as whom, gonn logs in with its mail password.");
  expect(said(one(line("tls.certificate")))).toContain("Change it in site.yaml and reload. It cannot be changed here: it names a file");
  expect(said(one(line("metrics.token-file")))).toContain("site.yaml has another value. It takes effect with the next reload.");
  for (const key of ["sync.interval", "mail.server", "tls.certificate", "metrics.token-file"]) {
    expect(one(line(key)).querySelector("button"), key).toBeNull();
  }
});

it("searches by name and words, and keeps the search in the address", async () => {
  const { all, one, address, type } = await open("?q=lockout");
  expect(all(".setting")).toHaveLength(0);
  expect(one(".table-empty").textContent).toBe("No setting has these words.");
  await type("input[type=search]", "STARTTLS port");
  expect(address.hash).toBe("#/settings?q=STARTTLS+port");
  await type("input[type=search]", "nntp listener");
  expect(all(".setting-key").map((key) => key.textContent)).toContain("nntp.starttls");
  expect(one("[role=status].table-count").textContent).toMatch(/^\d of 24$/);
});

it("changes a duration in its unit, and asks nothing if nobody loses anything", async () => {
  const { one, all, press, type, asked, bodies, address } = await open("?q=login");
  await press("Change web.login-wait");
  expect(address.hash).toBe("#/settings?q=login&open=web.login-wait");
  const number = one<HTMLInputElement>(".setting-number");
  expect([number.value, one<HTMLSelectElement>("select").value]).toEqual(["20", "seconds"]);
  asked.length = bodies.length = 0;
  await type(".setting-number", "45");
  await press("Save");
  expect(all("dialog")).toHaveLength(0);
  expect(bodies[asked.indexOf("PUT /settings/web.login-wait")]).toEqual({ value: "45s" });
  expect(said(one(line("web.login-wait")))).toContain("45 seconds");
  expect(said(one(line("web.login-wait")))).toContain("Saved.");
  expect(document.activeElement?.textContent).toBe("Change web.login-wait");
  expect(address.hash).toBe("#/settings?q=login");
});

it("has a field for each kind that the web may change", async () => {
  const fields: Record<string, string> = {};
  for (const { state } of example.settings.filter(({ state }) => state.web)) {
    const { one } = await open(`?open=${state.key}`);
    const input = one<HTMLInputElement>(".setting-form input");
    fields[state.kind] = `${input.type} ${input.getAttribute("role") ?? ""}${input.inputMode ?? ""}`;
    cleanUp();
  }
  expect(fields).toEqual({ string: "text ", address: "text ", boolean: "checkbox switch", "integer or 0": "text decimal", duration: "text decimal", integer: "text decimal" });
});

it("shows gonn's reason for a no at the field, and nowhere else", async () => {
  const no = new ApiError(422, "refused", 'path-identity must be <img src=x onerror=boom()>, not "a b"');
  const { one, all, press, type, root } = await open("?open=path-identity", {}, {}, { "PUT /settings/path-identity": no });
  await type(".form-input", "a b");
  await press("Save");
  await press("Change it");
  expect(all("dialog")).toHaveLength(0);
  expect(one(".form-error").textContent).toBe(no.message);
  expect(one(".form-input").getAttribute("aria-invalid")).toBe("true");
  expect(one<HTMLInputElement>(".form-input").value).toBe("a b");
  expect(all(".problem")).toHaveLength(0);
  expect(root.querySelectorAll("img")).toHaveLength(0);
});

it("says who loses the connection before it changes anything", async () => {
  const { one, press, asked, wait } = await open("?open=nntp.enabled");
  await wait(() => one<HTMLInputElement>("[role=switch]").click());
  asked.length = 0;
  await press("Save");
  expect(asked).toEqual(["GET /settings", "GET /connected"]);
  expect(said(one("dialog"))).toContain("2 peers that feed gonn, and 1 reader over NNTP");
  await wait(() => one("dialog .is-main").click());
  expect(asked).toHaveLength(2);
  await press("Save");
  await press("Change it");
  expect(asked).toContain("PUT /settings/nntp.enabled");
  expect(said(one(line("nntp.enabled")))).toContain("off");
});

it("can switch off itself, and says how to undo it before and after", async () => {
  const { one, all, press, wait } = await open("?open=web.admin");
  await wait(() => one<HTMLInputElement>("[role=switch]").click());
  await press("Save");
  expect(said(one("dialog"))).toMatch(/You lose this page\..*gonn config set web\.admin true/);
  await press("Change it and lose this page");
  expect(all("dialog, .setting")).toHaveLength(0);
  expect(said(one(".setting-moved"))).toContain("gonn config set web.admin true");
});

it("says where the page is after the web service has moved, although no answer came", async () => {
  const { one, press, type } = await open("?open=web.address", {}, {}, { "PUT /settings/web.address": offline() });
  await type(".form-input", "0.0.0.0:9443");
  await press("Save");
  await press("Change it and lose this page");
  expect(one<HTMLAnchorElement>(".setting-moved a").getAttribute("href")).toBe("https://news.example.net:9443/admin/");
  expect(said(one(".setting-moved"))).toContain("gonn config set web.address 0.0.0.0:8443");
});

it("stays if gonn did not take the new address", async () => {
  const { one, all, press, type } = await open("?open=web.address", {}, {}, { "PUT /settings/web.address": new ApiError(422, "refused", "gonn cannot listen on 0.0.0.0:80") });
  await type(".form-input", "0.0.0.0:80");
  await press("Save");
  await press("Change it and lose this page");
  expect(all(".setting-moved")).toHaveLength(0);
  expect(one(".form-error").textContent).toContain("cannot listen on 0.0.0.0:80");
});

it("saves a value that a flag hides without a question, since nothing happens now", async () => {
  const { press, wait, all, one, asked } = await open("?open=web.admin", { "web.admin": { set_by: "--web.admin", source: "flag" } });
  await wait(() => one<HTMLInputElement>("[role=switch]").click());
  await press("Save in site.yaml");
  expect(all("dialog, .setting-moved")).toHaveLength(0);
  expect(asked).toContain("PUT /settings/web.admin");
});

it("saves nothing over what somebody else has changed meanwhile", async () => {
  const { answers, alter } = gonn();
  const { one, press, type } = await start(answers, "?open=web.login-wait");
  await type(".setting-number", "45");
  alter("web.login-wait", { value: "30s" });
  await press("Save");
  expect(said(one(".stale"))).toMatch(/This was changed meanwhile.*Value in use20s30s/);
  expect(one<HTMLInputElement>(".setting-number").value).toBe("45");
});

it("asks by what gonn has now, and not by what the page showed first", async () => {
  const { answers, alter } = gonn({ "nntp.enabled": { value: "false" } });
  const { one, all, press, wait } = await start(answers, "");
  alter("nntp.enabled", { value: "true" }); // Somebody else, before the form is open.
  await press("Change nntp.enabled");
  await wait(() => one<HTMLInputElement>("[role=switch]").click());
  await press("Save");
  expect(said(one("dialog"))).toContain("Peers and readers cannot connect any more.");
  await wait(() => one("dialog .is-main").click());
  // What changes under the open form is shown, and nothing is asked about the old one.
  alter("nntp.enabled", { value: "false" });
  await press("Save");
  expect(all("dialog")).toHaveLength(0);
  expect(said(one(".stale"))).toContain("This was changed meanwhile");
});

it("names the value that gonn has now in the command that undoes a change", async () => {
  const { answers, alter } = gonn();
  const { one, press, type } = await start(answers, "");
  alter("web.address", { value: "0.0.0.0:7443" });
  await press("Change web.address");
  await type(".form-input", "0.0.0.0:9443");
  await press("Save");
  expect(said(one("dialog"))).toContain("gonn config set web.address 0.0.0.0:7443");
});

it("looks into the files again before it asks about a reload", async () => {
  const { answers, alter } = gonn();
  const { one, all, press } = await start({ ...answers, "POST /reload": { text: "" } }, "");
  alter("web.admin", { waiting: "false" }); // In site.yaml, over ssh.
  await press("Reload the files…");
  expect(said(one("dialog"))).toMatch(/web\.admin from on to off.*You lose this page/);
  await press("Cancel");
  expect(said(one(line("web.admin")))).toContain("site.yaml has off.");
  await press("Reload the files…");
  await press("Reload and lose this page");
  expect(all(".setting-moved")).toHaveLength(1);
});

it("changes nothing if it cannot look again", async () => {
  const { answers, one, all, press, type, asked } = await open("?open=web.login-wait");
  await type(".setting-number", "45");
  answers["GET /settings"] = refusal("internal");
  await press("Save");
  expect(one(".setting-form .problem-text").textContent).not.toBe("");
  await press("Reload the files…");
  expect(all("dialog")).toHaveLength(0);
  expect(asked.filter((each) => /^(PUT|POST)/.test(each))).toEqual([]);
});

it("shows the paths, and how to change them", async () => {
  const { one, press } = await open("?q=paths", {}, { paths: example.paths });
  expect(said(one(line("paths.storage")))).toMatch(/\/srv\/gonnfrom site\.yaml; the default is storage.*site\.yaml has \/srv\/news\. It takes effect when gonn starts again\.Change it in site\.yaml and start gonn again\.$/);
  expect(said(one("[aria-label=Paths]"))).toContain("stop it, move them, change the path in site.yaml and start it again");
  expect(one(line("paths.storage")).querySelector("button")).toBeNull();
  await press("Reload the files…");
  expect(said(one("dialog"))).toContain("The reload will fail, since site.yaml has another path for paths.storage than gonn uses.");
});

it("reloads the files, after it said what that brings, and shows gonn's words", async () => {
  const { one, press, asked } = await open("", { "nntp.enabled": { waiting: "false" } }, {}, { "POST /reload": { text: "reloaded site configuration\n" } });
  await press("Reload the files…");
  expect(said(one("dialog"))).toMatch(/nntp\.enabled from on to off.*2 peers that feed gonn/);
  await press("Reload");
  expect(asked).toContain("POST /reload");
  expect(said(one(".settings-said"))).toBe("reloaded site configuration");
});

it("says why a reload fails, and that it will", async () => {
  const no = new ApiError(422, "refused", "read site.yaml: line 3: did not find <b>expected</b> key");
  const { one, all, press } = await open("", {}, { site_yaml_error: "line 3" }, { "POST /reload": no });
  expect(said(one(".settings-said"))).toContain("so a reload fails and the settings here stay in use: line 3");
  await press("Reload the files…");
  await press("Reload");
  expect(one("dialog .problem-text").textContent).toBe(no.message);
  expect(all("dialog b")).toHaveLength(0);
});

it("says so if a reload takes this page away", async () => {
  const { one, press } = await open("", { "web.admin": { waiting: "false" } }, {}, { "POST /reload": { text: "" } });
  await press("Reload the files…");
  await press("Reload and lose this page");
  expect(said(one(".setting-moved"))).toContain("gonn config set web.admin true");
});

it("is only for full access", async () => {
  const { root, asked } = await showApp({ ...gonn().answers, "GET /session": readOnly }, "#/settings");
  expect(asked.filter((path) => path.includes("settings"))).toEqual([]);
  expect(root.querySelectorAll(".setting")).toHaveLength(0);
});

it("says why it has nothing to show", async () => {
  const { one } = await open("", {}, {}, { "GET /settings": refusal("internal") });
  expect(one(".problem-text").textContent).not.toBe("");
});
