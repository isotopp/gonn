// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Chart, maxSeries, smallLine, type ChartData, type ChartOptions } from "./chart";
import { areaOf, lineOf, runsOf, stacked } from "./marks";

const places = { x: (at: number) => 10 * at + 5, y: (value: number) => 100 - value, step: 10 };

describe("the marks", () => {
  it("never go across a gap", () => {
    expect(runsOf([null, 1, 2, null, null, 3, null])).toEqual([[1, 2], [5, 5]]);
    expect(lineOf([1, 2, null, 4, 5], places)).toBe("M5.0 99.0L15.0 98.0M35.0 96.0L45.0 95.0");
    expect(areaOf([1, null, 3], undefined, places)).toBe("M0.0 99.0L5.0 99.0L10.0 99.0L10.0 100.0L5.0 100.0L0.0 100.0ZM20.0 97.0L25.0 97.0L30.0 97.0L30.0 100.0L25.0 100.0L20.0 100.0Z");
  });

  it("show a single value as long as its step, and nothing without values", () => {
    expect(lineOf([null, 7, null], places)).toBe("M10.0 93.0L20.0 93.0");
    expect([lineOf([], places), lineOf([null], places), areaOf([null], undefined, places)]).toEqual(["", "", ""]);
  });

  it("are stacked, with a gap only where no series has a value", () => {
    expect(stacked([[1, null, null, 2], [3, 4, null], []], 4)).toEqual([[1, 0, null, 2], [4, 4, null, 2], [4, 4, null, 2]]);
  });
});

const bad = '<img src=x onerror=boom()>';
const options: ChartOptions = {
  title: "Articles", unit: "per-second", form: "areas", series: [{ label: "accepted" }, { label: bad, look: 4 }],
  metrics: [{ name: "gonn_articles_total", href: "/handbooks/operator/reference/metrics#gonn_articles_total" }],
};
// Tue, 29 Dec 2026, 14:00 in Berlin.
const data: ChartData = { from: Date.parse("2026-12-29T13:00:00Z") / 1000, step: 60, values: [[2, 4, null, null, null, 6], [1, 0, null, null, null, 3]] };

describe("the chart", () => {
  let chart: Chart;
  beforeEach(() => {
    vi.stubEnv("TZ", "Europe/Berlin");
    chart = new Chart();
    document.body.replaceChildren(chart.element);
  });
  afterEach(() => {
    chart.close();
    vi.unstubAllEnvs();
  });
  const all = (selector: string) => [...chart.element.querySelectorAll<HTMLElement>(selector)];
  const one = (selector: string) => all(selector)[0]!;
  const legend = () => all(".chart-legend-row").map((row) => [...row.children].map((cell) => cell.textContent));
  const press = (key: string) => one(".chart-plot").dispatchEvent(new KeyboardEvent("keydown", { key, cancelable: true }));

  it("has its title, a legend with the present and the mean, and a link to the metric", () => {
    chart.show(options, data);
    expect(chart.element.getAttribute("aria-labelledby")).toBe(one("h2").id);
    expect(one("h2").textContent).toBe("Articles");
    expect(legend()).toEqual([
      ["Now", "Mean"], [bad, "3/s", "1.33/s"], ["accepted", "6/s", "4/s"], ["Together", "9/s", "5.33/s"],
    ]);
    expect(one("a").getAttribute("href")).toBe("/handbooks/operator/reference/metrics#gonn_articles_total");
  });

  it("shows labels as text, and has no style of its own", () => {
    chart.show(options, data);
    one(".chart-toggle").click();
    expect(chart.element.outerHTML).not.toMatch(/\sstyle=|<style/);
    expect(all("img, script")).toEqual([]);
  });

  it("marks a gap and says so in the summary, but not the present minute, which has no value yet", () => {
    chart.show(options, data);
    expect(all(".chart-gap")).toHaveLength(1);
    expect(one("p.chart-spoken").textContent).toContain(
      "accepted: lowest 2/s, highest 6/s, mean 4/s.");
    expect(one("p.chart-spoken").textContent).toContain("There are no values from Tue 29 Dec, 14:02 to Tue 29 Dec, 14:05.");
    chart.show(options, { ...data, values: [[1, 2, 3, null], [1, 2, 3, null]] });
    expect(all(".chart-gap")).toEqual([]);
    chart.show({ ...options, sparse: true }, data);
    expect(all(".chart-gap")).toEqual([]);
  });

  it("moves a pointer by keyboard, which says the values of its time", () => {
    chart.show(options, data);
    const plot = one(".chart-plot");
    expect(plot.getAttribute("aria-valuetext")).toBe(`Now: accepted 6/s, ${bad} 3/s`);
    expect(press("ArrowLeft")).toBe(false);
    expect(plot.getAttribute("aria-valuetext")).toBe("Tue 29 Dec, 14:04: no values");
    press("Home");
    expect(plot.getAttribute("aria-valuenow")).toBe("0");
    expect(legend()[0]).toEqual(["Tue 29 Dec, 14:00", "Mean"]);
    expect(legend()[2]).toEqual(["accepted", "2/s", "4/s"]);
    expect(all(".chart-pointer-line, .chart-dot")).toHaveLength(3);
    press("ArrowLeft");
    expect(plot.getAttribute("aria-valuenow")).toBe("0");
    press("PageUp");
    expect(plot.getAttribute("aria-valuenow")).toBe("5");
    press("Escape");
    expect(legend()[0]![0]).toBe("Now");
    expect(press("a")).toBe(true);
  });

  it("follows the mouse and a finger", () => {
    chart.show(options, data);
    const plot = one(".chart-plot");
    const move = (type: string, clientX: number, pointerType = "mouse") => plot.dispatchEvent(new PointerEvent(type, { clientX, pointerType }));
    move("pointermove", 0);
    expect(plot.getAttribute("aria-valuenow")).toBe("0");
    move("pointermove", 5000);
    expect(plot.getAttribute("aria-valuenow")).toBe("5");
    move("pointerleave", 0);
    expect(legend()[0]![0]).toBe("Now");
    move("pointerdown", 0, "touch");
    move("pointerleave", 0, "touch");
    expect(legend()[0]![0]).toBe("Tue 29 Dec, 14:00");
  });

  it("keeps the pointer at its time when new values come", () => {
    chart.show(options, data);
    press("Home");
    press("ArrowRight");
    chart.show(options, { from: data.from + 60, step: 60, values: [[4, 5], [0, 1]] });
    expect(one(".chart-plot").getAttribute("aria-valuenow")).toBe("0");
    chart.show(options, { from: data.from + 600, step: 60, values: [[4, 5], [0, 1]] });
    expect(legend()[0]![0]).toBe("Now");
  });

  it("has a table with all values, the latest first and a gap in one row", () => {
    chart.show(options, data);
    one(".chart-toggle").click();
    expect(one(".chart-toggle").getAttribute("aria-pressed")).toBe("true");
    expect(one(".chart-plot").hidden).toBe(true);
    expect(one(".chart-caption").textContent).toContain("Europe/Berlin");
    expect(all(".chart-row").map((row) => [...row.children].map((cell) => cell.textContent))).toEqual([
      ["Time", "accepted", bad],
      ["Tue 29 Dec, 14:05", "6/s", "3/s"],
      ["Tue 29 Dec, 14:02 – 14:05", "no values"],
      ["Tue 29 Dec, 14:01", "4/s", "0/s"],
      ["Tue 29 Dec, 14:00", "2/s", "1/s"],
    ]);
  });

  it("says so when there is nothing, and draws a single value", () => {
    chart.show({ ...options, empty: "Nobody posted." }, { ...data, values: [[], []] });
    expect(one(".chart-empty").textContent).toBe("Nobody posted.");
    expect([".chart-plot", ".chart-toggle", ".chart-legend", ".chart-empty"].map((name) => one(name).hidden)).toEqual([true, true, true, false]);
    chart.show({ ...options, form: "lines", series: [{ label: "x" }] }, { ...data, values: [[null, 0, null]] });
    expect(one(".chart-empty").hidden).toBe(true);
    expect(one("path.chart-line").getAttribute("d")).toMatch(/^M[\d.]+ 166\.0L[\d.]+ 166\.0$/);
    // One series needs no key.
    expect(all(".chart-key")).toEqual([]);
  });

  it("takes the present values as given, and has no more series than colours", () => {
    chart.show({ ...options, beside: "highest" }, { ...data, now: [7, null] });
    expect(legend().slice(1).map((row) => row[1])).toEqual(["–", "7/s", "7/s"]);
    expect(legend()[0]![1]).toBe("Highest");
    expect(() => chart.show({ ...options, series: Array.from({ length: maxSeries + 1 }, () => ({ label: "x" })) }, data)).toThrow();
  });
});

it("a small line has the height of its part of the highest", () => {
  expect(smallLine([5, 10], 10).querySelector(".chart-line")!.getAttribute("d")).toBe("M30.0 12.0L90.0 2.0");
  expect(smallLine([0], 0).outerHTML).not.toContain("NaN");
});
