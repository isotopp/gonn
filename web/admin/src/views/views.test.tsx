// @vitest-environment happy-dom
import { useState } from "preact/hooks";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Page } from "../logic/pages";
import { full, offline, readOnly, refusal, settled, site } from "../logic/testing";
import { Confirm } from "./confirm";
import { Field } from "./field";
import { useLoaded } from "./load";
import { ShownPassword } from "./password";
import { useQuery } from "./query";
import { shownRows, Table } from "./table";
import { cleanUp, show, showApp } from "./testing";

afterEach(cleanUp);

const bad = '<img src=x onerror=boom()><script>boom()</script>';
const text = (title: string) => () => <p class="content">{title}</p>;
const pages: Page[] = [
  { path: "/", title: "Overview", access: "read-only", view: text("the overview") },
  { path: "/journal", title: "Journal", access: "full", chapter: "15-security", view: text("the journal") },
  { path: "/peers", title: "Peers", access: "read-only", view: text("the peers") },
  { path: "/peers/:peer", title: ({ peer }) => peer!, access: "read-only", view: ({ params }) => <p class="content">{params.peer}</p> },
];
const menu = (all: (selector: string) => HTMLElement[]) => all(".pages-link").map((link) => link.textContent);

describe("the frame", () => {
  it("shows the site, the account, the menu and the page", async () => {
    const { one, all } = await showApp({}, "#/journal", pages);
    expect(one("#site").textContent).toBe(site.name);
    expect(one("#account").textContent).toBe("kris");
    expect(menu(all)).toEqual(["Overview", "Journal", "Peers"]);
    expect(one("[aria-current=page]").textContent).toBe("Journal");
    expect(one("h1").textContent).toBe("Journal");
    expect(one(".content").textContent).toBe("the journal");
    expect(one(".page-header a").getAttribute("href")).toBe("/handbooks/operator/handbook/15-security");
    expect(document.title).toBe("Journal · news.example.net · gonn");
    expect(document.activeElement).toBe(document.body);
  });

  it("has only what a read-only account may see, and a clear page for the rest", async () => {
    const view = vi.fn(() => null);
    const { one, all, asked } = await showApp({ "GET /session": readOnly }, "#/journal", pages.map((page) => (page.access === "full" ? { ...page, view } : page)));
    expect(menu(all)).toEqual(["Overview", "Peers"]);
    expect(one("#account").textContent).toBe("zoe, read-only");
    expect(one(".page").textContent).toContain("This page is for accounts with full access. Yours, zoe, is read-only");
    expect(view).not.toHaveBeenCalled();
    expect(asked).toEqual(["GET /session", "r GET /site"]);
  });

  it("says that an address has no page, and still leads to the others", async () => {
    const { one, all } = await showApp({}, "#/nothing", pages);
    expect(one("h1").textContent).toBe("No such page");
    expect(menu(all)).toHaveLength(3);
  });

  it("moves the focus to the heading of the next page, and closes the menu", async () => {
    const { one, all, app, address, press, wait } = await showApp({}, "", pages);
    await press("Menu");
    expect(one(".pages-button").getAttribute("aria-expanded")).toBe("true");
    await wait(() => {
      address.hash = all(".pages-link")[2]!.getAttribute("href")!;
      app.addressChanged();
    });
    expect(one(".content").textContent).toBe("the peers");
    expect(document.activeElement).toBe(one("h1"));
    expect(one(".pages-button").getAttribute("aria-expanded")).toBe("false");
  });

  it("keeps the focus if the menu leads to the page that is shown", async () => {
    const { one, press } = await showApp({}, "", pages);
    await press("Menu");
    one(".pages-link").focus();
    await press("Overview");
    expect(one(".pages").classList.contains("is-open")).toBe(false);
    expect(document.activeElement).toBe(one("h1"));
  });

  it("gives the focus back to its button when Escape closes the menu", async () => {
    const { one, press, wait } = await showApp({}, "", pages);
    await press("Menu");
    await wait(() => one(".pages-link").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
    expect(one(".pages").classList.contains("is-open")).toBe(false);
    expect(document.activeElement).toBe(one(".pages-button"));
  });

  it("shows names from the address and from gonn as text", async () => {
    const { root, one } = await showApp(
      { "GET /session": { ...full, name: bad }, "GET /site": { ...site, name: bad } }, `#/peers/${encodeURIComponent(bad)}`, pages);
    expect([one("h1"), one(".content"), one("#site"), one("#account")].map((element) => element.textContent)).toEqual([bad, bad, bad, bad]);
    expect(root.querySelectorAll("img, script")).toHaveLength(0);
    expect(one("[aria-current]").textContent).toBe("Peers");
  });

  it("says since when gonn does not answer, and keeps the page", async () => {
    const { one, all, app, answers, press, wait } = await showApp({}, "", pages);
    answers["GET /session"] = offline();
    await wait(() => app.check());
    expect(one("#connection").textContent).toMatch(/^gonn has not answered since \d\d:\d\d:\d\d\./);
    expect(one(".content").textContent).toBe("the overview");
    answers["GET /session"] = full;
    await press("Try now");
    expect(all(".connection-text")).toHaveLength(0);
  });

  it("shows only how to load the page again after another build came", async () => {
    const { one, all, app, reload, press, wait } = await showApp({ "GET /x": refusal("reload") }, "#/peers", pages);
    await wait(() => app.get("/x").catch(() => undefined));
    expect(one("h1").textContent).toBe("gonn has another version now");
    expect(document.activeElement).toBe(one("h1"));
    expect(all(".content, nav")).toHaveLength(0);
    await press("Load again");
    expect(reload).toHaveBeenCalledOnce();
  });
});

describe("the login", () => {
  it("shows nothing of the site, and then the page that was asked for", async () => {
    const { one, root, type, wait, bodies, asked } = await showApp({ "GET /session": refusal("no_session"), "POST /session": full }, "#/peers", pages);
    expect(root.textContent).not.toContain(site.name);
    expect(root.textContent).toContain("localhost:8443");
    expect(document.activeElement).toBe(one("#username"));
    await type("#username", "kris");
    await type("#password", "secret");
    await wait(() => one("form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
    expect(bodies[asked.indexOf("POST /session")]).toEqual({ name: "kris", password: "secret" });
    expect(document.activeElement).toBe(one("h1"));
    expect(one("h1").textContent).toBe("Peers");
  });

  it("says what was wrong, forgets the password and waits for another one", async () => {
    let answer!: (value: unknown) => void;
    const { one, type, wait } = await showApp({ "GET /session": refusal("no_session"), "POST /session": () => new Promise((done) => (answer = done)) });
    await type("#username", "kris");
    await type("#password", "secret");
    await wait(() => one("form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
    expect(one<HTMLButtonElement>(".login-button").disabled).toBe(true);
    await wait(() => answer(refusal("login_failed")));
    expect(one("[role=alert]").textContent).toBe("Wrong name or password.");
    expect(one<HTMLInputElement>("#password").value).toBe("");
    expect(document.activeElement).toBe(one("#password"));
  });

  it("shows the command that makes the first account", async () => {
    const { one } = await showApp({ "GET /session": refusal("no_accounts") });
    expect(one(".login .notice").textContent).toContain("gonn admin add <name>");
  });

  it("follows a logout", async () => {
    const { one, all, press } = await showApp({}, "", pages);
    await press("Log out");
    expect(one("h1").textContent).toBe("Log in");
    expect(all(".content, nav, header")).toHaveLength(0);
  });
});

describe("useLoaded", () => {
  it("keeps the answer before while a query is on its way, but not that of another path", async () => {
    let done!: (answer: unknown) => void;
    const slow = () => new Promise((answer) => (done = answer));
    const view: Page["view"] = ({ app, params, query }) => {
      const { data, loading } = useLoaded<string>(app, `/things/${params.name}`, { query });
      return <p class="content">{data}{loading && "…"}</p>;
    };
    const { app, answers, one, wait } = await showApp({ "GET /things/a": "all of a" }, "#/a", [{ path: "/:name", title: "Things", access: "read-only", view }]);
    expect(one(".content").textContent).toBe("all of a");
    answers["GET /things/a"] = answers["GET /things/b"] = slow;
    await wait(() => app.setQuery({ by: "zoe" }));
    expect(one(".content").textContent).toBe("all of a…");
    await wait(() => done("zoe's"));
    expect(one(".content").textContent).toBe("zoe's");
    await wait(() => app.go("#/b"));
    expect(one(".content").textContent).toBe("…");
  });
});

describe("a table", () => {
  interface Peer { readonly name: string; readonly queue: number }
  const columns = [
    { title: "Peer", text: ({ name }: Peer) => name, show: ({ name }: Peer) => <a href="#/">{name}</a> },
    { title: "Queue", text: ({ queue }: Peer) => queue, number: true },
  ];
  const some = [{ name: "alpha", queue: 3 }, { name: bad, queue: 40 }];
  const cells = (all: (selector: string) => HTMLElement[]) => all("tbody tr").map((row) => [...row.children].map((cell) => cell.textContent));

  it("names its columns and rows, and shows text as text", async () => {
    const { all, one, root } = await show(<Table label="Peers" columns={columns} rows={some} rowId={({ name }) => name} empty="No peers." />);
    expect(all("th[scope=col]").map((head) => head.textContent)).toEqual(["Peer", "Queue"]);
    expect(cells(all)).toEqual([["alpha", "3"], [bad, "40"]]);
    expect(one("tbody th").getAttribute("scope")).toBe("row");
    expect(root.querySelectorAll("img, script, input")).toHaveLength(0);
  });

  it("is filtered by all its texts, from the address", async () => {
    const view: Page["view"] = ({ app }) => <Table label="Peers" columns={columns} rows={some} rowId={({ name }) => name} empty="No peers." filter={useQuery(app, "filter")} />;
    const { all, one, type, address } = await showApp({}, "#/?filter=alp", [{ path: "/", title: "Peers", access: "read-only", view }]);
    expect(cells(all)).toEqual([["alpha", "3"]]);
    await type("[type=search]", "40");
    expect(cells(all)).toEqual([[bad, "40"]]);
    expect([one("[role=status].table-count").textContent, address.hash]).toEqual(["1 of 2", "#/?filter=40"]);
    await type("[type=search]", "nobody");
    expect(one(".table-empty").textContent).toBe("Nothing matches the filter.");
  });

  it("shows many rows only on demand, and says so if there is none", async () => {
    const rows = Array.from({ length: shownRows + 1 }, (_, at) => ({ name: `peer-${at}`, queue: at }));
    const { all, press } = await show(<Table label="Peers" columns={columns} rows={rows} rowId={({ name }) => name} empty="No peers." />);
    expect(all("tbody tr")).toHaveLength(shownRows);
    await press("Show more");
    expect(all("tbody tr")).toHaveLength(shownRows + 1);
    const { one } = await show(<Table label="Peers" columns={columns} rows={[]} rowId={({ name }) => name} empty="No peers." />);
    expect(one(".table-empty").textContent).toBe("No peers.");
  });
});

it("a field belongs to its label, its hint and its error", async () => {
  const view = (error?: string) => <Field label="Group" hint="Such as local.test" error={error}>{(input) => <input {...input} />}</Field>;
  const { one } = await show(view());
  const input = one("input");
  const described = () => input.getAttribute("aria-describedby")!.split(" ").map((id) => document.getElementById(id)!.textContent);
  expect(one<HTMLLabelElement>("label").htmlFor).toBe(input.id);
  expect([described(), input.hasAttribute("aria-invalid")]).toEqual([["Such as local.test"], false]);
  await show(view(bad));
  expect([described(), input.getAttribute("aria-invalid")]).toEqual([["Such as local.test", bad], "true"]);
});

describe("the question before a loss", () => {
  async function ask(work: () => Promise<unknown>) {
    const closed = vi.fn();
    function Page() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <h1 id="title" tabIndex={-1}>Groups</h1>
          <button onClick={() => setOpen(true)}>Remove…</button>
          {open && (
            <Confirm title="Remove local.test?" action="Remove the group" onConfirm={work} onClose={(done) => {
              closed(done);
              setOpen(false);
            }}>{`12 articles go.\n${bad}`}</Confirm>
          )}
        </>
      );
    }
    const shown = await show(<Page />);
    shown.one("button").focus();
    await shown.press("Remove…");
    return { ...shown, closed };
  }

  it("shows the daemon's own words as text, and can be left without a change", async () => {
    const work = vi.fn(async () => undefined);
    const { one, all, press, closed, root } = await ask(work);
    expect(one("dialog").getAttribute("aria-labelledby")).toBe("dialog-title");
    expect(one(".confirm-text").textContent).toBe(`12 articles go.\n${bad}`);
    expect(root.querySelectorAll("img, script")).toHaveLength(0);
    await press("Cancel");
    expect(all("dialog")).toHaveLength(0);
    expect(closed.mock.calls).toEqual([[false]]);
    expect(work).not.toHaveBeenCalled();
  });

  it("does it once, and then the focus is on the heading, since the button may be gone", async () => {
    let finish!: () => void;
    const work = vi.fn(() => new Promise<void>((done) => (finish = done)));
    const { one, press, wait, closed } = await ask(work);
    await press("Remove the group");
    expect(one(".is-danger").textContent).toBe("Working…");
    await press("Working…");
    expect(work).toHaveBeenCalledTimes(1);
    await wait(finish);
    await new Promise((done) => setTimeout(done));
    expect(closed.mock.calls).toEqual([[true]]);
    expect(work).toHaveBeenCalledOnce();
    expect(document.activeElement).toBe(one("h1"));
  });

  it("stays and says why it failed", async () => {
    const { one, press, closed } = await ask(async () => { throw refusal("refused"); });
    await press("Remove the group");
    expect(one("dialog [role=alert]").textContent).toBe("the group local.test does not exist");
    expect(one<HTMLButtonElement>(".is-danger").disabled).toBe(false);
    expect(closed).not.toHaveBeenCalled();
    await settled();
  });
});

describe("a password that was made up", () => {
  afterEach(() => void vi.unstubAllGlobals());

  it("is copied, or selected if the browser refuses that", async () => {
    vi.stubGlobal("navigator", { clipboard: { writeText: () => Promise.reject(new Error("no")) } });
    document.execCommand = vi.fn(() => false);
    const shown = await show(<ShownPassword name="alice" password="abc-def" onHide={() => undefined} />);
    await shown.press("Copy");
    expect(getSelection()!.toString()).toBe("abc-def");
    expect(shown.one("[role=status]").textContent).toContain("copy it with Ctrl+C or Cmd+C");
    document.execCommand = vi.fn(() => true);
    await shown.press("Copy");
    expect(shown.one("[role=status]").textContent).toBe("Copied.");
  });
});

it("moves the focus to the title if the question went with the thing that it was about", async () => {
  const page = (asks: boolean) => <><h1 id="title" tabIndex={-1}>Things</h1>{asks && (
    <Confirm title="Remove it?" action="Remove" onClose={() => {}} onConfirm={async () => {
      await show(page(false));
    }}>It is gone then.</Confirm>)}</>;
  const { one } = await show(page(true));
  one("#confirm .is-danger").focus();
  one("#confirm .is-danger").click();
  await vi.waitFor(() => expect(document.activeElement!.id).toBe("title"));
});
