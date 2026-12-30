// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from "vitest";
import example from "../../../../internal/adminapi/examples/storage.json";
import statsExample from "../../../../internal/adminapi/examples/metrics.json";
import { ApiError } from "../logic/api";
import type { Configuration, Rules, StorageAnswer } from "../logic/storage";
import { readOnly } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

afterEach(cleanUp);

const site = example as StorageAnswer;
const metrics = { "GET /stats": statsExample.stats, "GET /metrics/history": (_: unknown, path: string) => ({
  from: 1_798_600_000, to: 1_798_600_120, step: 60, series: new URLSearchParams(path.split("?")[1]).getAll("series").map((name) => ({ name, kind: "gauge", values: [1, 2] })),
}) };
const open = async (answer: unknown = site, hash = "#/storage") => {
  const page = await showApp({ ...metrics, "GET /storage": answer }, hash);
  // Without the buttons, which storage-changes.test.tsx has.
  const texts = (selector: string) => page.all(selector).map((element) => {
    const copy = element.cloneNode(true) as HTMLElement;
    copy.querySelectorAll(".space-name button").forEach((button) => button.remove());
    return copy.textContent;
  });
  return { ...page, texts };
};
const active = site.rules!.active;
const rules = (active: Configuration, proposed: Configuration | null = null): Rules => ({ active, proposed });

describe("the storage with full access", () => {
  it("shows metabufs with their buffers and how long they keep articles", async () => {
    const { texts, all } = await open();
    expect(texts(".space-metabuf .space-name bdi")).toEqual(["main", "bin", "archive", "fresh", "broken", "old", "junk", "local"]);
    expect(texts(".keeps")).toEqual(["About 13 days", "About 2.5 days", "For ever", "Not known yet", "About 100 days", "Takes no articles", "About 6 days"]);
    expect(texts(".space tbody:nth-of-type(1) .table-row:not(.space-metabuf) .table-cell")).toEqual([
      "main0retiredready for removal", "100 GiB", "100 %", "0", "main1retiredauto-remove", "100 GiB", "100 %", "48,211", "main2current", "100 GiB", "100 %", "2,000,000",
    ]);
    expect(all(".space tbody:nth-of-type(1) .table-row")).toHaveLength(4);
  });

  it("shows damage as what it is", async () => {
    const { all, texts } = await open();
    const broken = all(".space tbody")[4]!;
    expect(broken.textContent).toContain("current member: unknown (read the turn: input/output error)");
    expect(broken.textContent).toContain("buffer write failed: input/output error");
    expect([...broken.querySelectorAll(".is-bad")].map((badge) => badge.textContent)).toEqual(["missing", "failed"]);
    expect(texts(".space tbody:nth-of-type(5) .table-row:nth-of-type(2) .table-cell")).toEqual(["lostmissing", "–", "–", "–"]);
  });

  it("shows the staged state beside the present one, in words and at its place", async () => {
    const { texts, one } = await open();
    expect(texts(".staged-list li")).toEqual([
      "New metabuf local", "New buffer bin2 of 100 GiB in metabuf bin", "New buffer local of 100 GiB in metabuf local",
      "Rule cancels goes: control.cancel to trash", "New rule local, at place 2: local.* to local",
      "Rule binaries changes, takes alt.binaries.* instead of alt.binaries.*,!alt.binaries.test, moves from place 2 to 3", "Metabuf old goes",
    ]);
    expect(one(".staged-actions").textContent).toBe("Apply…Drop…");
    expect(texts(".rules tbody .table-row")).toEqual([
      "–cancelsstaged: goescontrol.cancelto trashNot stored", "1.historycomp.*,de.comp.*to archiveFor ever", "2.localstaged: newlocal.*to local",
      "3.binariesstaged: changednow 2.alt.binaries.*now alt.binaries.*,!alt.binaries.testto binAbout 2.5 days", "4.defaultEverything else *to mainAbout 13 days",
    ]);
    expect(texts(".space .is-staged .space-name")).toEqual(["bin2staged: new", "oldstaged: goes", "localstaged: new", "localstaged: new"]);
  });

  it("has nothing about staging when nothing is staged, and a word for an empty site", async () => {
    const { all, texts } = await open({ metabufs: [], rules: rules({ rules: [], metabufs: [], buffers: [] }) });
    expect(all(".staged, .is-staged")).toEqual([]);
    expect(texts(".storage-part .table-empty")).toEqual(["There are no metabufs.", "There are no rules."]);
  });

  it("says once that there is no day of history", async () => {
    const { root, texts } = await open({ ...site, metabufs: site.metabufs.map((metabuf) => ({ ...metabuf, keeps: { ...metabuf.keeps, days: null, why: "no_history" } })) });
    expect(root.textContent!.match(/not measured a whole day/g)).toHaveLength(1);
    expect(new Set(texts(".keeps"))).toEqual(new Set(["Not known yet"]));
  });

  it("shows thirty buffers and a hundred rules, with a field to find one", async () => {
    const metabufs = Array.from({ length: 10 }, (_, at) => ({ ...site.metabufs[0]!, name: `m${at}`, buffers: site.metabufs[0]!.buffers.map((buffer) => ({ ...buffer, name: `m${at}-${buffer.name}` })) }));
    const many = Array.from({ length: 100 }, (_, at) => ({ name: `r${at}`, groups: at === 99 ? "*" : `alt.g${at}.*`, to: `m${at % 10}` }));
    const { all, type, texts, address } = await open({ metabufs, rules: rules({ ...active, rules: many }) });
    expect([all(".space tbody .table-row").length, all(".rules tbody .table-row").length]).toEqual([40, 100]);
    await type(".rules .table-filter-field", "g42");
    expect(texts(".rules tbody .table-row")).toEqual(["43.r42alt.g42.*to m2About 13 days"]);
    expect(address.hash).toContain("rule=g42");
  });

  it("shows the metabufs without rules, in the words of the command", async () => {
    const { one, all } = await open({ metabufs: site.metabufs, rules: null, rules_error: "storage-proposed.yaml must contain one storage document" });
    expect(one(".notice").textContent).toContain("storage-proposed.yaml must contain one storage document");
    expect([all(".space-metabuf").length, all(".rules").length]).toEqual([7, 0]);
  });

  it("keeps the charts when the storage cannot be read", async () => {
    const { one, texts } = await open(new ApiError(500, "internal", "It broke."));
    expect(one(".problem").textContent).toContain("It broke.");
    expect(texts(".metrics-facts dt")).toEqual(["Article store", "Buffers"]);
  });

  it("shows names and errors from the server only as text", async () => {
    const bad = "<img src=x onerror=alert(1)>\u202e";
    const metabuf = { ...site.metabufs[4]!, name: bad, buffers: site.metabufs[4]!.buffers.map((buffer) => ({ ...buffer, name: bad + buffer.name, failed: bad })) };
    const odd: Configuration = { rules: [{ name: bad, groups: bad, to: bad }], metabufs: [{ name: bad, members: [bad] }], buffers: [{ name: bad, capacity_bytes: null, capacity_bytes_error: bad, state: bad }] };
    const { all, root } = await open({ metabufs: [metabuf], rules: rules({ rules: [], metabufs: [], buffers: [] }, odd) });
    expect(all("img, [style]:not(svg *)")).toEqual([]);
    const walker = document.createTreeWalker(root, 4);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (node.textContent!.includes("\u202e")) {
        expect(node.parentElement!.closest("bdi"), node.textContent!).not.toBeNull();
      }
    }
  });
});

it("asks for nothing of this for a read-only account", async () => {
  const page = await showApp({ ...metrics, "GET /session": readOnly, "GET /storage": site }, "#/storage");
  expect(page.asked.some((each) => each.endsWith(" /storage"))).toBe(false);
  expect(page.all(".storage-part, .storage-title, .storage-form, .staged-actions")).toEqual([]);
  expect(page.all(".metrics-facts dt")).toHaveLength(2);
});
