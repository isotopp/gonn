// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest";
import handbook from "../../../../docs/handbook/08-peers.md?raw";
import patterns from "../../../../internal/adminapi/examples/patterns.json";
import both from "../../../../internal/adminapi/examples/peer.json";
import list from "../../../../internal/adminapi/examples/peers.json";
import { legacyCosts } from "../logic/peers";
import { readOnly, refusal, type Answer } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

afterEach(() => {
  cleanUp();
  vi.restoreAllMocks();
});

const madeUp = /[2-9A-Za-z]{5}(-[2-9A-Za-z]{5}){3}/;
const entry = (name: string) => list.peers.find(({ state }) => state.name === name)!;

/** The settings of a peer, or the page for a new one, with a gonn that takes every change. */
async function open(name: string | undefined, own: Record<string, Answer> = {}) {
  const path = `/peers/${name}`;
  const calls = ["/outbound", "/inbound", "/legacy/outbound", "/legacy/inbound"].flatMap((feed) => [`POST ${path}${feed}`, `DELETE ${path}${feed}`]);
  const all = [...calls, ...["/limit", "/request", "/path-identities", "/logins/ben", "/logins/zoe/password"].map((call) => `POST ${path}${call}`), `DELETE ${path}/logins/zoe`];
  const marks: (string | undefined)[] = [];
  const taken = (_: unknown, __: string, headers: Record<string, string>) => void marks.push(headers["Gonn-Mark"]);
  const known = name === "both.example" ? both : list.peers.find(({ state }) => state.name === name);
  const shown = await showApp({
    "GET /peers": list, "POST /patterns/try": patterns[0], ...(known ? { [`GET ${path}`]: known } : {}), ...Object.fromEntries(all.map((call) => [call, taken])), ...own,
  }, name && known ? `#${path}/settings` : "#/new-peer");
  const form = (title: string) => shown.one(`form[aria-label="${title}"]`);
  const within = (title: string, label: string) => {
    const id = [...form(title).querySelectorAll("label")].find((each) => each.textContent === label)!.getAttribute("for");
    return `[id="${id}"]`;
  };
  return {
    ...shown, marks, form, within,
    submit: (title: string) => shown.wait(() => form(title).dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }))),
    fill: (title: string, label: string, value: string) => shown.type(within(title, label), value),
    select: (title: string, label: string, value: string) => shown.wait(() => {
      const field = shown.one<HTMLSelectElement>(within(title, label));
      field.value = value;
      field.dispatchEvent(new Event("change", { bubbles: true }));
    }),
    choose: (label: string) => shown.wait(() => shown.all("label").find((each) => each.textContent!.includes(label))!.querySelector("input")!.click()),
    /** Types the name into the open dialog. */
    confirm: (typed: string) => shown.type("dialog input", typed),
    /** What was sent to change something. */
    sent: () => shown.asked.flatMap((request, at) => (/^(POST|DELETE) \/peers/.test(request) ? [[request, shown.bodies[at]]] : [])),
  };
}

describe("the feed to a peer", () => {
  it("shows what is there, and the CA file only with its command", async () => {
    const { form, one, within, all } = await open("both.example");
    expect(["Host and port", "Login name", "TLS", "Name in the certificate", "Password", "Connections at most"].map((label) => one<HTMLInputElement>(within("Feed to it", label)).value))
      .toEqual(["news.both.example:119", "our-login", "starttls", "feed.both.example", "", "8"]);
    expect(form("Feed to it").textContent).toContain("CA file: peers/both-ca.pem.");
    expect(form("Feed to it").textContent).toContain("gonn peer outbound set both.example --tls-ca <file>");
    expect(form("Feed to it").textContent).not.toContain("Begin paused");
    expect(all("[style], b")).toHaveLength(0);
  });

  it.each([
    ["Host and port", "news.both.example:563"], ["Host and port", "NEWS.both.example:119"], ["Login name", "other"], ["Name in the certificate", "evil.example"], ["TLS", "implicit"],
  ])("wants the password with another %s", async (label, value) => {
    const { fill, select, submit, form, sent } = await open("both.example");
    await (label === "TLS" ? select : fill)("Feed to it", label, value);
    await submit("Feed to it");
    expect(form("Feed to it").textContent).toContain("Type the password again.");
    expect(sent()).toEqual([]);
    await fill("Feed to it", "Password", "fixture-new");
    await submit("Feed to it");
    expect(sent()).toMatchObject([["POST /peers/both.example/outbound", { password: "fixture-new" }]]);
  });

  it("keeps the stored password for another number of connections, and sends nothing that is the same", async () => {
    const { fill, submit, form, sent, marks } = await open("both.example");
    await submit("Feed to it");
    expect(form("Feed to it").textContent).toContain("gonn has this already.");
    await fill("Feed to it", "Connections at most", "17");
    await submit("Feed to it");
    expect(form("Feed to it").textContent).toContain("A number from 1 to 16.");
    await fill("Feed to it", "Connections at most", "2");
    await submit("Feed to it");
    expect(sent()).toEqual([["POST /peers/both.example/outbound", {
      address: "news.both.example:119", username: "our-login", tls_mode: "starttls", tls_name: "feed.both.example", password: "", connections: 2, paused: false,
    }]]);
    expect(marks).toEqual([both.mark]);
  });

  it("says what gonn refuses, and clears the password only when it was taken", async () => {
    const shown = await open("both.example", { "POST /peers/both.example/outbound": refusal("refused") });
    await shown.fill("Feed to it", "Password", "fixture-new");
    await shown.submit("Feed to it");
    expect(shown.form("Feed to it").querySelector(".problem")!.textContent).toBe(refusal("refused").message);
    shown.answers["POST /peers/both.example/outbound"] = undefined;
    await shown.submit("Feed to it");
    expect(shown.one<HTMLInputElement>(shown.within("Feed to it", "Password")).value).toBe("");
    expect(shown.app.kept.size).toBe(0);
  });

  it("does not keep the password over the end of the session", async () => {
    const shown = await open("both.example", { "POST /peers/both.example/outbound": refusal("no_session") });
    await shown.fill("Feed to it", "Host and port", "news.both.example:563");
    await shown.fill("Feed to it", "Password", "fixture-new");
    await shown.submit("Feed to it");
    expect(JSON.stringify([...shown.app.kept])).toContain("news.both.example:563");
    expect(JSON.stringify([...shown.app.kept]) + shown.address.hash).not.toContain("fixture-new");
  });

  it("shows what somebody else changed, and changes nothing then", async () => {
    const now = { mark: "2", state: { ...both.state, outbound: { ...both.state.outbound, address: "other.example:119" } } };
    const shown = await open("both.example", { "POST /peers/both.example/outbound": Object.assign(refusal("changed"), { present: now }) });
    await shown.fill("Feed to it", "Connections at most", "2");
    await shown.submit("Feed to it");
    expect(shown.all(".stale tbody tr").map((row) => [...row.children].map((cell) => cell.textContent))).toEqual([["Feed to it: address", "news.both.example:119", "other.example:119"]]);
  });

  it("ends with the name typed, and says that the password goes", async () => {
    const { press, confirm, one, sent, answers } = await open("both.example");
    await press("End the feed to it…");
    expect(one("dialog").textContent).toMatch(/the login and the password are deleted.*the CA file.*waiting articles and the groups stay/);
    expect(one<HTMLButtonElement>("dialog .is-danger").disabled).toBe(true);
    await confirm("both.example");
    answers["GET /peers/both.example"] = { mark: "2", state: { ...both.state, outbound: null } };
    await press("End the feed");
    await vi.waitFor(() => expect(document.activeElement).toBe(one("h1")));
    expect(sent()).toEqual([["DELETE /peers/both.example/outbound", undefined]]);
  });

  it("can begin paused if it is new", async () => {
    const { fill, submit, choose, sent, form } = await open("in.example");
    await submit("Feed to it");
    expect(form("Feed to it").textContent).toContain("The feed needs the password that the peer gave you.");
    await fill("Feed to it", "Host and port", "[2001:db8::1]:563");
    await fill("Feed to it", "Login name", "us");
    await fill("Feed to it", "Password", "fixture-new");
    await choose("Begin paused");
    await submit("Feed to it");
    expect(sent()).toMatchObject([["POST /peers/in.example/outbound", { address: "[2001:db8::1]:563", paused: true, tls_mode: "implicit" }]]);
  });
});

describe("the feed from a peer", () => {
  it("gets a password that is made up and shown once", async () => {
    const shown = await open("both.example");
    expect(shown.all('form[aria-label="Feed from it"]')).toHaveLength(0);
    await shown.press("Change the login…");
    expect(document.activeElement).toBe(shown.one(shown.within("Feed from it", "Login name")));
    await shown.submit("Feed from it");
    const [[request, body]] = shown.sent() as [[string, { password: string }]];
    expect([request, body]).toEqual(["POST /peers/both.example/inbound", { username: "both-in", password: expect.stringMatching(madeUp) }]);
    expect(shown.one(".secret-value").textContent).toBe(body.password);
    await shown.press("Hide it");
    expect(shown.root.innerHTML).not.toContain(body.password);
  });

  it("is not told a password that gonn refused", async () => {
    const shown = await open("both.example", { "POST /peers/both.example/inbound": refusal("refused") });
    await shown.press("Change the login…");
    await shown.submit("Feed from it");
    expect(shown.all(".secret-value")).toHaveLength(0);
  });
});

describe("the groups, the names in Path and the logins", () => {
  it("saves the limit and the request by themselves, and counts the groups in both", async () => {
    const { fill, submit, sent, asked, bodies } = await open("both.example");
    expect(asked.flatMap((request, at) => (request === "POST /patterns/try" ? [bodies[at]] : []))).toContainEqual({ patterns: "*,!alt.binaries.*", also: "comp.*,sci.*" });
    await fill("Groups that you allow", "Limit", "comp.*");
    await submit("Groups that you allow");
    await fill("Groups that it requests", "Request", "");
    await submit("Groups that it requests");
    expect(sent()).toEqual([["POST /peers/both.example/limit", { groups: "comp.*" }], ["POST /peers/both.example/request", { groups: "" }]]);
  });

  it("says once what is wrong with a limit, and sends nothing", async () => {
    const { fill, submit, form, sent, answers } = await open("both.example");
    await fill("Groups that you allow", "Limit", "lo..cal");
    answers["POST /patterns/try"] = patterns[1];
    await submit("Groups that you allow");
    expect(form("Groups that you allow").textContent!.split(patterns[1]!.problem!)).toHaveLength(2);
    expect(sent()).toEqual([]);
  });

  it("takes names in Path with spaces, commas and lines, and none for the name of the peer", async () => {
    const { fill, submit, sent } = await open("both.example");
    await fill("Names in Path", "Names in Path", "a.example, b.example\nc.example\n");
    await submit("Names in Path");
    await fill("Names in Path", "Names in Path", " ");
    await submit("Names in Path");
    expect(sent().map(([, body]) => body)).toEqual([{ path_identities: ["a.example", "b.example", "c.example"] }, { path_identities: [] }]);
  });

  it("adds a login, gives one another password and removes one, once the peer is named", async () => {
    const { form, fill, submit, sent, wait, one, press, confirm } = await open("both.example");
    await fill("Logins of its staff", "New login", "ben");
    await submit("Logins of its staff");
    expect(one(".secret").textContent).toContain("ben");
    await wait(() => one('[aria-label="Another password for zoe"]').click());
    await submit("Logins of its staff");
    expect(one(".secret").textContent).toContain("zoe");
    await wait(() => one('[aria-label="Remove zoe…"]').click());
    expect(one("#confirm").textContent).toContain("Remove the login zoe of both.example?");
    await press("Remove the login"); // It needs the name of the peer first.
    expect(sent()).toHaveLength(2);
    await confirm("both.example");
    await press("Remove the login");
    expect(form("Logins of its staff").textContent).not.toContain("The new password of zoe is set.");
    expect(sent()).toEqual([
      ["POST /peers/both.example/logins/ben", { password: expect.stringMatching(madeUp) }],
      ["POST /peers/both.example/logins/zoe/password", { password: expect.stringMatching(madeUp) }],
      ["DELETE /peers/both.example/logins/zoe", undefined],
    ]);
  });
});

describe("a legacy peer", () => {
  it("costs what the handbook says", () => {
    const text = handbook.replace(/\[([^\]]*)\]\([^)]*\)/g, "$1");
    for (const [cost, more] of legacyCosts) {
      expect(text).toContain(`- **${cost}** ${more}`);
    }
  });

  it("has only an address and where it comes from", async () => {
    const { form, fill, submit, sent } = await open("inn.example");
    expect(form("Feed to it").textContent! + form("Feed from it").textContent!).not.toMatch(/password|TLS|login/i);
    await fill("Feed to it", "Host", "news.inn.example:1119");
    await submit("Feed to it");
    await fill("Feed from it", "Comes from", "192.0.2.1 192.0.2.2");
    await submit("Feed from it");
    expect(sent()).toEqual([
      ["POST /peers/inn.example/legacy/outbound", { address: "news.inn.example:1119", connections: 4, paused: false }],
      ["POST /peers/inn.example/legacy/inbound", { from: ["192.0.2.1", "192.0.2.2"] }],
    ]);
  });

  it("is made of a normal one only after the costs were read", async () => {
    const shown = await open("both.example");
    const { press, confirm, one, sent, answers, fill, submit, form } = shown;
    await press("Make it a legacy peer…");
    for (const [cost] of legacyCosts) {
      expect(one("dialog").textContent).toContain(cost);
    }
    expect(one("dialog").textContent).toContain("Articles that arrive before the new feed is there are not queued");
    expect(sent()).toEqual([]);
    await confirm("both.example");
    answers["GET /peers/both.example"] = { mark: "2", state: { ...both.state, inbound: null, outbound: null } };
    await press("End both feeds");
    expect(sent().map(([request]) => request)).toEqual(["DELETE /peers/both.example/outbound", "DELETE /peers/both.example/inbound"]);
    expect(shown.marks).toEqual([both.mark, "2"]);
    expect(form("Feed to it").textContent).not.toContain("Password");
    await vi.waitFor(() => expect(document.activeElement).toBe(one("h1")));
    // It was asked a moment ago.
    await fill("Feed to it", "Host", "news.both.example");
    await submit("Feed to it");
    expect(sent().at(-1)).toEqual(["POST /peers/both.example/legacy/outbound", { address: "news.both.example", connections: 4, paused: false }]);
  });

  it("says why the second feed did not end, and ends the rest at a second try", async () => {
    const { press, confirm, one, all, sent, answers, form } = await open("both.example", { "DELETE /peers/both.example/inbound": refusal("refused") });
    await press("Make it a legacy peer…");
    await confirm("both.example");
    answers["GET /peers/both.example"] = { mark: "2", state: { ...both.state, outbound: null } };
    await press("End both feeds");
    expect(one("dialog .problem").textContent).toBe(refusal("refused").message);
    expect(one("dialog").textContent).toContain("First, the feed from it ends now");
    expect(form("Feed to it").textContent).toContain("Password"); // Not legacy yet.
    answers["DELETE /peers/both.example/inbound"] = undefined;
    answers["GET /peers/both.example"] = { mark: "3", state: { ...both.state, inbound: null, outbound: null } };
    await press("End the feed");
    expect(sent().map(([request]) => request)).toEqual(["DELETE /peers/both.example/outbound", "DELETE /peers/both.example/inbound", "DELETE /peers/both.example/inbound"]);
    expect(all("dialog")).toHaveLength(0);
    expect(form("Feed to it").textContent).not.toContain("Password");
  });

  it("asks before a peer without a feed gets a legacy one", async () => {
    const { choose, fill, submit, one, press, sent } = await open("idle.example");
    await choose("Legacy: without both");
    await fill("Feed from it", "Comes from", "192.0.2.1");
    await submit("Feed from it");
    expect(one("dialog").textContent).toContain(legacyCosts[1]![0]);
    expect(sent()).toEqual([]);
    await press("Set up the legacy feed");
    expect(sent()).toEqual([["POST /peers/idle.example/legacy/inbound", { from: ["192.0.2.1"] }]]);
  });
});

describe("a new peer", () => {
  it("is made with its first feed, and only if there is none of that name", async () => {
    const shown = await open("new.example");
    const { fill, submit, sent, marks, one, form, choose } = shown;
    await fill("Feed to it", "Name of the peer", "New.Example");
    await fill("Feed to it", "Host and port", "news.new.example:563");
    await fill("Feed to it", "Login name", "us");
    await fill("Feed to it", "Password", "fixture-new");
    await submit("Feed to it");
    expect(form("Feed to it").textContent).toContain("Up to 128 lowercase letters");
    expect(sent()).toEqual([]);
    await fill("Feed to it", "Name of the peer", "new.example");
    await fill("Feed to it", "Names in Path", "path.new.example");
    await choose("Begin paused");
    await submit("Feed to it");
    expect(sent()).toEqual([["POST /peers/new.example/outbound", {
      address: "news.new.example:563", username: "us", password: "fixture-new", tls_mode: "implicit", tls_name: "", connections: 4, paused: true, path_identities: ["path.new.example"],
    }]]);
    expect(marks).toEqual(["none"]);
    expect(one(".peer-links a").getAttribute("href")).toBe("#/peers/new.example/settings");
  });

  it("that sends to gonn gets a password that is shown once", async () => {
    const { choose, fill, submit, one, sent } = await open("new.example");
    await choose("From it: it sends you articles");
    await fill("Feed from it", "Name of the peer", "new.example");
    await fill("Feed from it", "Login name", "them");
    await submit("Feed from it");
    expect(one(".secret-value").textContent).toBe((sent()[0]![1] as { password: string }).password);
  });

  it("with a name that is taken changes nothing", async () => {
    const shown = await open("new.example", { "POST /peers/new.example/legacy/outbound": Object.assign(refusal("changed"), { present: { mark: "2", state: entry("in.example").state } }) });
    await shown.choose("Legacy: without both");
    await shown.fill("Feed to it", "Name of the peer", "new.example");
    await shown.fill("Feed to it", "Host", "news.new.example");
    await shown.submit("Feed to it");
    await shown.press("Set up the legacy feed");
    expect(shown.all("form")).not.toHaveLength(0);
    expect(shown.one(".stale:not([aria-labelledby=costs-title])").textContent).toMatch(/already/);
  });
});

it("needs full access", async () => {
  for (const name of ["both.example", undefined]) {
    cleanUp();
    const { root, asked } = await open(name, { "GET /session": readOnly });
    expect(root.textContent).toContain("This page is for accounts with full access.");
    expect(asked.filter((request) => request.includes("/peers"))).toEqual([]);
  }
});
