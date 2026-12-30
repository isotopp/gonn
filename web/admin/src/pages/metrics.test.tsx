// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from "vitest";
import { stats } from "../../../../internal/adminapi/examples/metrics.json";
import { always, type History } from "../logic/history";
import { waitingFor } from "../logic/plans";
import { readOnly, refusal, type Answer } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

afterEach(cleanUp);

const names = (path: string) => new URLSearchParams(path.split("?")[1]).getAll("series");

/** A history with the same value for all time, but for the series that `values` knows. */
function history(values: (name: string) => readonly (number | null)[] | undefined = () => undefined): Answer {
  return (_: unknown, path: string): History => {
    const query = new URLSearchParams(path.split("?")[1]);
    const step = Number(query.get("step"));
    return {
      from: 1_798_600_000, to: 1_798_600_000 + 4 * step, step,
      series: names(path).map((name) => ({ name, kind: "gauge", values: values(name) ?? [1, 2, null, 3] })),
    };
  };
}
const running = { ...stats, admission: { state: "running", reason: "" } };
const answers = (own: Record<string, Answer> = {}) => ({ "GET /metrics/history": history(), "GET /session": readOnly, "GET /overview": { articles: null, peers }, "GET /stats": running, ...own });
const peer = (name: string, inbound: object | null, outbound: object | null) => ({ name, inbound, outbound });
const feed = (waiting: number | null = 0, paused = false, connections = 2) => ({ paused, waiting, connections });
/** As a read-only account sees them. The pages for full access are in peers.test.tsx. */
const peers = [peer("both.example", { paused: false }, feed(20_431, true)), peer("in.example", { paused: true }, null), peer("none.example", null, null)];
const sent = (name: string, waiting = 0) => ({ ...stats.outbound[0]!, name, waiting, open_connections: 2 });

describe("the pages of the metrics", () => {
  it.each([
    ["/feed", ["Articles by decision", "Size of accepted articles", "Time to answer peers", "Offers put off"]],
    ["/storage", ["Free space", "How busy the writer is", "Time for commits and syncs", "Work left for compactions", "Syncs of the buffers"]],
    ["/readers", ["Posts", "How long readers wait", "Requests of the web newsreader", "Sessions in the web newsreader"]],
    ["/searches", ["Searches", "Time for a search", "How far the header file is behind", "Size of the header file"]],
    ["/peers", ["Queues"]],
    ["/peers/both.example", ["Articles that wait for it", "Its answers", "Time until it answers", "Connections to it"]],
  ])("%s has its charts, also for a read-only account", async (path, titles) => {
    const { all, root } = await showApp(answers(), `#${path}`);
    expect(all(".chart-title").map((title) => title.textContent)).toEqual(titles);
    expect(all(".chart-plot").filter((plot) => !plot.hidden)).toHaveLength(titles.length);
    expect(root.querySelectorAll("[style]")).toHaveLength(0);
  });

  it("have the period in the address, and ask gonn for it", async () => {
    const { all, one, app, address, asked, wait } = await showApp(answers(), "#/feed");
    expect(all(".period").map((link) => link.textContent)).toEqual(["Hour", "Day", "Week", "90 days"]);
    expect(all(".period[aria-current]").map((link) => link.textContent)).toEqual(["Day"]);
    expect(asked.filter((request) => request.includes("/metrics/history")).map((request) => /from=-\d+&step=\d+/.exec(request)![0])).toEqual(["from=-86400&step=300", "from=-600&step=60"]);
    asked.length = 0;
    await wait(() => {
      address.hash = all(".period")[3]!.getAttribute("href")!;
      app.addressChanged();
    });
    expect(address.hash).toBe("#/feed?period=quarter");
    expect(one(".period[aria-current]").textContent).toBe("90 days");
    expect(asked.map((request) => /from=-\d+&step=\d+/.exec(request)?.[0])).toEqual(["from=-7776000&step=86400"]);
    // The charts stayed, and their focus with them.
    expect(all(".chart")).toHaveLength(4);
  });

  it("show the charts of before, dimmed, until those of the next period are there", async () => {
    let answer: (() => void) | undefined;
    const { all, app, address, answers: now, wait } = await showApp(answers(), "#/feed");
    now["GET /metrics/history"] = (body: unknown, path: string) => new Promise((done) => (answer = () => done((history() as (body: unknown, path: string) => History)(body, path))));
    await wait(() => {
      address.hash = "#/feed?period=week";
      app.addressChanged();
    });
    expect(all(".chart.is-loading")).toHaveLength(4);
    await wait(() => answer!());
    expect(all(".chart.is-loading")).toHaveLength(0);
  });

  it("of a new site say when the first values come", async () => {
    for (const path of ["/feed", "/storage", "/peers", "/peers/both.example"]) {
      const { all, root } = await showApp(answers({ "GET /metrics/history": history(() => []) }), `#${path}`);
      expect(root.textContent, path).toContain("There are no values yet.");
      expect(all(".chart")).toHaveLength(0);
      cleanUp();
    }
  });

  it("say what is not there, if only some of it is not", async () => {
    const { all } = await showApp(answers({ "GET /metrics/history": history((name) => (name === always ? undefined : [])) }), "#/searches");
    expect(all(".chart-empty").map((text) => text.textContent)[0]).toContain("search.enabled");
  });

  it("say why there is no history, and ask again on demand", async () => {
    const { one, all, answers: now, press } = await showApp(answers({ "GET /metrics/history": refusal("no_history") }), "#/feed");
    expect(one("[role=alert]").textContent).toContain("There is no history of the metrics at the moment.");
    now["GET /metrics/history"] = history();
    await press("Try again");
    expect(all(".chart")).toHaveLength(4);
  });

  it("say that gonn takes no articles", async () => {
    const { root } = await showApp(answers({ "GET /stats": stats }), "#/feed");
    expect(root.textContent).toContain(`gonn takes no articles at the moment: ${stats.admission.reason}`);
  });
});

describe("the page of the peers", () => {
  const rows = (all: (selector: string) => HTMLElement[]) => all(".table-row").map((row) => [...row.children].map((cell) => cell.textContent!));

  it("has all peers with their feeds, and a link to each that keeps the period", async () => {
    const { all } = await showApp(answers(), "#/peers?period=week");
    expect(rows(all)).toEqual([
      ["both.example", "to it (paused)from it", "20,431", "2", "up to 3", "2/s"],
      ["in.example", "from it (paused)", "–", "–", "–", "–"],
      ["none.example", "none", "–", "–", "–", "–"],
    ]);
    expect(all(".table-row .link").map((link) => link.getAttribute("href"))[0]).toBe("#/peers/both.example?period=week");
    expect(all(".table-filter")).toHaveLength(0);
  });

  it("copes with a hundred peers: five queues, a filter, and three requests", async () => {
    const many = Array.from({ length: 100 }, (_, at) => `news${at}.example`);
    const queue = (name: string) => (name.startsWith("gonn_outbound_waiting") ? [0, Number(/news(\d+)/.exec(name)![1])] : undefined);
    const { all, one, asked, type } = await showApp(answers({
      "GET /metrics/history": history(queue), "GET /overview": { articles: null, peers: many.map((name) => peer(name, null, feed())) },
    }), "#/peers");
    expect(one(".chart-title").textContent).toBe("The five longest queues");
    expect(all(".chart-label").map((label) => label.textContent)).toEqual(["news99.example", "news98.example", "news97.example", "news96.example", "news95.example"]);
    expect(all(".table-row")).toHaveLength(100);
    expect(asked.filter((request) => request.includes("from=-86400")).length).toBeLessThan(7);
    await type(".table-filter-field", "news42");
    expect(rows(all).map(([name]) => name)).toEqual(["news42.example"]);
  });

  it("says so if there are none, and shows only the table if gonn sends to nobody", async () => {
    const none = await showApp(answers({ "GET /overview": { articles: null, peers: [] } }), "#/peers");
    expect(none.root.textContent).toContain("This site has no peers yet.");
    cleanUp();
    const { all } = await showApp(answers({ "GET /overview": { articles: null, peers: [peer("in.example", { paused: false }, null)] } }), "#/peers");
    expect([all(".chart").length, all(".table-row").length]).toEqual([0, 1]);
  });
});

describe("the page of a peer", () => {
  it("has its present state beside the charts", async () => {
    const { all, one } = await showApp(answers({ "GET /stats": { ...running, outbound: [{ ...sent("both.example"), waiting: null, accepted: 7, refused: 1, deferred: 2 }] } }), "#/peers/both.example");
    expect(one("h1").textContent).toBe("both.example");
    expect(all(".fact").map((fact) => [...fact.children].map((part) => part.textContent))).toEqual([
      ["Feed to it", "paused"], ["Feed from it", "on"], ["Waiting now", "unknown, the queue cannot be read"],
      ["In the 3 days 4 hours since gonn started", "took 7, refused 1, deferred 2"],
    ]);
  });

  it("without a feed to it says where the numbers of the site are, and asks for no history", async () => {
    const { root, all, one, asked } = await showApp(answers(), "#/peers/in.example?period=hour");
    expect(root.textContent).toContain("gonn sends nothing to this peer");
    expect(one(".notice .link").getAttribute("href")).toBe("#/feed?period=hour");
    expect(all(".chart")).toHaveLength(0);
    expect(asked.filter((request) => request.includes("history"))).toEqual([]);
  });

  it("that is gone shows what is left of its past", async () => {
    const { root, all } = await showApp(answers(), "#/peers/gone.example");
    expect(root.textContent).toContain("gonn has no peer with this name.");
    expect(all(".chart")).toHaveLength(4);
  });

  it("shows a hostile name as text", async () => {
    const bad = '<img src=x onerror="boom()">\u202e';
    const answer = answers({ "GET /overview": { articles: null, peers: [peer(bad, null, feed())] }, "GET /stats": { ...running, outbound: [sent(bad)] } });
    const one = await showApp(answer, `#/peers/${encodeURIComponent(bad)}`);
    expect(one.one("h1 bdi").textContent).toBe(bad);
    expect(one.asked.some((request) => names(request).includes(waitingFor(bad)))).toBe(true);
    cleanUp();
    const { root, all } = await showApp(answer, "#/peers");
    expect(all(".chart-label").map((label) => [label.tagName, label.textContent])).toEqual([["BDI", bad]]);
    expect(all("tbody bdi")[0]!.textContent).toBe(bad);
    expect(root.querySelectorAll("img")).toHaveLength(0);
  });
});
