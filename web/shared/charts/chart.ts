// A chart over time, made with DOM calls: lines or stacked areas, with the values under a
// pointer that mouse, touch and keyboard can move, a table of all values, and a summary
// for a screen reader. It needs no library and no framework.
//
//   import "../../shared/charts/colours.css";      // And colours-dark.css, if the page has a dark set.
//   import "../../shared/charts/chart.css";
//
//   const chart = new Chart();
//   place.append(chart.element);
//   chart.show({ title: "Waiting for you", unit: "count", series: [{ label: "Articles" }] },
//     { from: 1798700400, step: 60, values: [[3, 4, null, 7]] });   // Again with each new answer.
//   chart.close();                                  // When it leaves the page.
//
// All texts are shown as text, so a label may come from anybody. Times are those of the
// browser's zone: the page says that once, with zoneName.

import { areaOf, known, lineOf, runsOf, stacked, type Places, type Values } from "./marks";
import { spanText, stepText, timeAxis, valueAxis, valueText, zoneName, type Unit } from "./scale";

export type { Values } from "./marks";
export { valueText, zoneName, type Unit } from "./scale";

/** How many series a chart can have, since there are so many colours and dashes. */
export const maxSeries = 5;

export interface SeriesOptions {
  readonly label: string;
  /** Its colour and dash, 1 to 5; its place in the list if left out. The same thing keeps the same one in all charts. */
  readonly look?: number;
}

export interface ChartOptions {
  readonly title: string;
  readonly unit: Unit;
  /** `lines` if left out. Areas are stacked, so their values must be parts of a whole. */
  readonly form?: "lines" | "areas";
  readonly series: readonly SeriesOptions[];
  /** What stands beside the present value to compare it with, over the whole time. `mean` if left out. */
  readonly beside?: "mean" | "highest" | "lowest";
  /** A sentence below the title: what the chart shows, or what to look for. */
  readonly note?: string;
  /** What it means if there is no value at all. */
  readonly empty?: string;
  /** Set if a time without a value only means that nothing happened then. */
  readonly sparse?: boolean;
  /** The metrics behind the chart, each with the address of its description. */
  readonly metrics?: readonly { readonly name: string; readonly href: string }[];
}

export interface ChartData {
  /** The beginning of the first step, in Unix seconds, and the length of each. */
  readonly from: number;
  readonly step: number;
  /** For each series in the options, a value for each step. A list may be empty. */
  readonly values: readonly Values[];
  /** The present values, if the last ones of `values` stand for too long a time to be that. */
  readonly now?: readonly (number | null)[];
  /** Set while newer values are on their way. */
  readonly loading?: boolean;
}

const height = 190;
const [above, below, right] = [10, 24, 10];
/** About the width of a digit on the axis. */
const digit = 6.8;

const [mean, highest, lowest] = [
  (all: readonly number[]) => all.reduce((sum, value) => sum + value, 0) / all.length,
  (all: readonly number[]) => all.reduce((a, b) => Math.max(a, b)),
  (all: readonly number[]) => all.reduce((a, b) => Math.min(a, b)),
];
const besides = { mean: { title: "Mean", of: mean }, highest: { title: "Highest", of: highest }, lowest: { title: "Lowest", of: lowest } };
const numbers = (values: Values) => values.filter((value) => value !== null);

let charts = 0;

export class Chart {
  readonly element: HTMLElement;
  private options: ChartOptions | undefined;
  private data: ChartData | undefined;
  /** The step under the pointer. */
  private at: number | undefined;
  private tableOpen = false;
  private width = 0;
  private places: Places = { x: () => 0, y: () => 0, step: 1 };

  private readonly title: HTMLElement;
  private readonly note = html("p", "chart-note");
  private readonly toggle = html("button", "chart-toggle", "Table");
  private readonly summary = html("p", "chart-spoken");
  private readonly legend = html("table", "chart-legend");
  private readonly plot = html("div", "chart-plot");
  private readonly table = html("div", "chart-table");
  private readonly empty = html("p", "chart-empty");
  private readonly foot = html("p", "chart-foot");
  private readonly pointer = svg("g", "chart-pointer");
  private readonly watch: ResizeObserver | undefined;

  /** The page has a heading above the charts if theirs is an h3. */
  constructor(heading: "h2" | "h3" = "h2") {
    this.title = html(heading, "chart-title");
    this.element = html("section", "chart");
    this.title.id = `chart-${++charts}`;
    this.element.setAttribute("aria-labelledby", this.title.id);
    this.toggle.type = "button";
    this.toggle.setAttribute("aria-pressed", "false");
    this.toggle.setAttribute("aria-describedby", this.title.id);
    this.toggle.addEventListener("click", () => {
      this.tableOpen = !this.tableOpen;
      this.toggle.setAttribute("aria-pressed", String(this.tableOpen));
      this.draw();
    });

    // A screen reader says the text of a slider's value whenever it changes.
    const { plot } = this;
    plot.tabIndex = 0;
    plot.setAttribute("role", "slider");
    plot.setAttribute("aria-valuemin", "0");
    plot.addEventListener("keydown", (event) => this.key(event));
    plot.addEventListener("pointerdown", (event) => this.follow(event));
    plot.addEventListener("pointermove", (event) => this.follow(event));
    // A finger leaves whenever it is lifted, and the values should stay then.
    plot.addEventListener("pointerleave", (event) => event.pointerType === "mouse" && this.point(undefined));
    plot.addEventListener("blur", () => this.point(undefined));
    this.table.tabIndex = 0;
    this.table.setAttribute("role", "group");

    const head = html("div", "chart-head");
    head.append(this.title, this.toggle);
    this.element.append(head, this.note, this.summary, this.legend, plot, this.table, this.empty, this.foot);
    if (typeof ResizeObserver === "function") {
      this.watch = new ResizeObserver(() => {
        if (plot.clientWidth !== this.width && plot.clientWidth > 0) {
          this.draw();
        }
      });
      this.watch.observe(plot);
    }
  }

  /** Shows these values in place of those before. The pointer stays at its time. */
  show(options: ChartOptions, data: ChartData): void {
    if (options.series.length > maxSeries) {
      throw new Error(`A chart has at most ${maxSeries} series`);
    }
    const time = this.at === undefined ? undefined : this.data!.from + this.at * this.data!.step;
    this.options = options;
    this.data = data;
    const at = time === undefined ? undefined : Math.floor((time - data.from) / data.step);
    this.at = at !== undefined && at >= 0 && at < this.length ? at : undefined;
    this.element.classList.toggle("is-loading", data.loading ?? false);
    this.title.textContent = options.title;
    this.note.textContent = options.note ?? "";
    this.note.hidden = !options.note;
    this.foot.replaceChildren(...(options.metrics ?? []).flatMap(({ name, href }, at) => {
      const link = html("a", "chart-metric", name);
      link.href = href;
      link.target = "_blank";
      link.rel = "noopener";
      link.append(html("span", "chart-spoken", " (opens a new tab)"));
      return [at === 0 ? `Metric${options.metrics!.length > 1 ? "s" : ""}: ` : ", ", link];
    }));
    this.foot.hidden = this.foot.childNodes.length === 0;
    this.draw();
  }

  /** Ends its watch over the width. */
  close(): void {
    this.watch?.disconnect();
  }

  private get length(): number {
    return Math.max(0, ...this.data!.values.map((values) => values.length));
  }

  private get highest(): number {
    const { form, series } = this.options!;
    const lines = form === "areas" ? stacked(this.data!.values, this.length).slice(series.length - 1) : this.data!.values;
    return Math.max(0, ...lines.flatMap((values) => (values.length > 0 ? [highest([0, ...numbers(values)])] : [])));
  }

  private words(value: number | null | undefined): string {
    return value == null ? "–" : valueText(value, this.options!.unit, this.highest);
  }

  private look(at: number): string {
    return `is-${this.options!.series[at]!.look ?? at + 1}`;
  }

  // Drawing

  private draw(): void {
    const { options, data } = this;
    if (!options || !data) {
      return;
    }
    const some = data.values.some((values) => values.some((value) => value !== null));
    this.toggle.hidden = this.summary.hidden = this.legend.hidden = !some;
    this.plot.hidden = !some || this.tableOpen;
    this.table.hidden = !some || !this.tableOpen;
    this.empty.hidden = some;
    this.empty.textContent = data.loading ? "Loading…" : options.empty ?? "There are no values for this time.";
    if (!some) {
      this.plot.replaceChildren();
      this.table.replaceChildren();
      return;
    }
    this.summary.textContent = this.summaryText();
    if (this.tableOpen) {
      this.drawTable();
    } else {
      this.table.replaceChildren();
      this.drawPlot();
    }
    this.point(this.tableOpen ? undefined : this.at);
  }

  private drawPlot(): void {
    const { options, data, length, plot } = this;
    const { from, step, values } = data!;
    const to = from + length * step;
    this.width = plot.clientWidth;
    const width = this.width || 640;
    const axis = valueAxis(this.highest, options!.unit);
    const left = Math.ceil(Math.max(...axis.lines.map(({ text }) => text.length)) * digit) + 8;
    const top = above + (axis.title ? 16 : 0);
    const [wide, high] = [Math.max(width - left - right, 10), height - top - below];
    const x = (time: number) => left + (time - from) / (to - from) * wide;
    const y = (value: number) => top + high * (1 - value / axis.top);
    this.places = { x: (at) => x(from + (at + 0.5) * step), y, step: wide / length };

    const picture = svg("svg", "chart-picture", { width, height, viewBox: `0 0 ${width} ${height}`, "aria-hidden": "true", focusable: "false" });
    if (axis.title) {
      picture.append(svg("text", "chart-axis", { x: 0, y: 12 }, axis.title));
    }
    for (const { at, text } of axis.lines) {
      const line = Math.round(y(at)) + 0.5;
      picture.append(
        svg("line", at === 0 ? "chart-ground-line" : "chart-grid", { x1: left, x2: left + wide, y1: line, y2: line }),
        svg("text", "chart-axis", { x: left - 6, y: line + 4, "text-anchor": "end" }, text),
      );
    }
    // Over the grid, so that no line goes through the words.
    if (!options!.sparse) {
      const has = known(values, length);
      for (const [first, last] of runsOf(has.map((has) => (has ? null : 0)))) {
        // The value of the present step comes at its end.
        if (last < length - 1 || last - first > 1) {
          const [begin, end] = [x(from + first * step), x(from + (last + 1) * step)];
          picture.append(svg("rect", "chart-gap", { x: begin.toFixed(1), y: top, width: (end - begin).toFixed(1), height: high }));
          if (end - begin > 80) {
            picture.append(svg("text", "chart-gap-text", { x: ((begin + end) / 2).toFixed(1), y: top + high / 2, "text-anchor": "middle" }, "no values"));
          }
        }
      }
    }
    for (const { at, text } of timeAxis(from, to, wide / 68)) {
      const [place, half] = [x(at), text.length * digit / 2];
      picture.append(svg("line", "chart-grid", { x1: place.toFixed(1), x2: place.toFixed(1), y1: top + high, y2: top + high + 4 }));
      if (place - half >= 0 && place + half <= width) {
        picture.append(svg("text", "chart-axis", { x: place.toFixed(1), y: height - 6, "text-anchor": "middle" }, text));
      }
    }

    if (options!.form === "areas") {
      const sums = stacked(values, length);
      for (const [at, sum] of sums.entries()) {
        picture.append(svg("path", `chart-area ${this.look(at)}`, { d: areaOf(sum, sums[at - 1], this.places) }));
      }
      for (const [at, sum] of sums.entries()) {
        // Where a series adds nothing, its line would hide that of the one below.
        const line = sum.map((sum, i) => (values[at]![i] ? sum : null));
        picture.append(svg("path", `chart-line ${this.look(at)}`, { d: lineOf(line, this.places) }));
      }
    } else {
      // The first one is the most important, so it is on top.
      for (const [at, line] of [...values.entries()].reverse()) {
        picture.append(svg("path", `chart-line ${this.look(at)}`, { d: lineOf(line, this.places) }));
      }
    }
    picture.append(this.pointer);
    plot.replaceChildren(picture);
    plot.setAttribute("aria-label", `${options!.title}: a time, moved with the arrow keys`);
    plot.setAttribute("aria-valuemax", String(length - 1));
  }

  // The pointer

  private follow(event: PointerEvent): void {
    const { length, places } = this;
    const at = Math.round((event.clientX - this.plot.getBoundingClientRect().left - places.x(0)) / places.step);
    this.point(Math.min(Math.max(at, 0), length - 1));
  }

  private key(event: KeyboardEvent): void {
    const last = this.length - 1;
    const at = this.at ?? last;
    const next = {
      ArrowLeft: at - 1, ArrowDown: at - 1, ArrowRight: this.at === undefined ? last : at + 1, ArrowUp: this.at === undefined ? last : at + 1,
      PageDown: at - 10, PageUp: at + 10, Home: 0, End: last, Escape: undefined,
    };
    if (!(event.key in next) || event.altKey || event.ctrlKey || event.metaKey) {
      return;
    }
    if (event.key !== "Escape") {
      event.preventDefault(); // The page would scroll.
    }
    const to = next[event.key as keyof typeof next];
    this.point(to === undefined ? undefined : Math.min(Math.max(to, 0), last));
  }

  /** Shows the values at a step, or without one, those of now. */
  private point(at: number | undefined): void {
    const { options, data, length, places, pointer, plot } = this;
    if (!options || !data || length === 0) {
      return;
    }
    this.at = at;
    pointer.replaceChildren();
    if (at !== undefined) {
      const x = places.x(at).toFixed(1);
      pointer.append(svg("line", "chart-pointer-line", { x1: x, x2: x, y1: above, y2: height - below }));
      const lines = options.form === "areas" ? stacked(data.values, length) : data.values;
      for (const [series, line] of lines.entries()) {
        if (data.values[series]![at] != null && !(options.form === "areas" && data.values[series]![at] === 0)) {
          pointer.append(svg("circle", `chart-dot ${this.look(series)}`, { cx: x, cy: places.y(line[at]!).toFixed(1), r: 4 }));
        }
      }
    }
    this.drawLegend();
    const shown = at === undefined ? this.present() : data.values.map((values) => values[at] ?? null);
    const time = at === undefined ? "Now" : spanText(data.from + at * data.step, data.step);
    plot.setAttribute("aria-valuenow", String(at ?? length - 1));
    plot.setAttribute("aria-valuetext", `${time}: ${shown.every((value) => value === null) ? "no values"
      : options.series.map(({ label }, i) => `${label} ${shown[i] == null ? "no value" : this.words(shown[i])}`).join(", ")}`);
  }

  /** The present values: those given, or else the latest within the last five steps. */
  private present(): (number | null)[] {
    const { now, values } = this.data!;
    return values.map((values, at) => (now ? now[at] ?? null : numbers(values.slice(-5)).at(-1) ?? null));
  }

  private drawLegend(): void {
    const { options, data, at, length } = this;
    const { series, beside = "mean", form = "lines" } = options!;
    const values = at === undefined ? this.present() : data!.values.map((values) => values[at] ?? null);
    const row = (name: Node, value: number | null, all: readonly number[]) => {
      const row = html("tr", "chart-legend-row");
      const head = html("th", series.length > 1 ? "chart-legend-name is-keyed" : "chart-legend-name");
      head.scope = "row";
      head.append(name);
      row.append(head, html("td", "chart-legend-value is-now", this.words(value)), html("td", "chart-legend-value", all.length > 0 ? this.words(besides[beside].of(all)) : "–"));
      return row;
    };
    const head = html("tr", "chart-legend-row");
    // The time under the pointer is long, so it has the room above the names too.
    const now = html("th", "chart-legend-head", at === undefined ? "Now" : spanText(data!.from + at * data!.step, data!.step));
    now.colSpan = 2;
    const other = html("th", "chart-legend-head", besides[beside].title);
    now.scope = other.scope = "col";
    head.append(now, other);
    const rows = series.map(({ label }, at) => {
      const name = document.createDocumentFragment();
      if (series.length > 1) {
        const key = svg("svg", "chart-key", { width: 26, height: 12, "aria-hidden": "true", focusable: "false" });
        if (form === "areas") {
          key.append(svg("rect", `chart-area ${this.look(at)}`, { x: 0, y: 3, width: 26, height: 9 }));
        }
        key.append(svg("path", `chart-line ${this.look(at)}`, { d: `M0 ${form === "areas" ? 3 : 6}H26` }));
        name.append(key);
      }
      name.append(html("bdi", "chart-label", label));
      return row(name, values[at] ?? null, numbers(data!.values[at] ?? []));
    });
    if (form === "areas") {
      // As in the picture: the last one is on top.
      rows.reverse();
      if (series.length > 1) {
        const sum = values.every((value) => value === null) ? null : values.reduce<number>((sum, value) => sum + (value ?? 0), 0);
        rows.push(row(html("span", "chart-label", "Together"), sum, numbers(stacked(data!.values, length).at(-1)!)));
      }
    }
    this.legend.replaceChildren(head, ...rows);
  }

  // Words

  private summaryText(): string {
    const { options, data, length } = this;
    const { from, step, values } = data!;
    const to = from + length * step;
    const lines = options!.series.map(({ label }, at) => {
      const all = numbers(values[at] ?? []);
      return all.length === 0 ? `${label}: no values.` : `${label}: lowest ${this.words(lowest(all))}, highest ${this.words(highest(all))}, mean ${this.words(mean(all))}.`;
    });
    const gaps = options!.sparse ? [] : runsOf(known(values, length).map((has) => (has ? null : 0))).filter(([first, last]) => last < length - 1 || last - first > 1);
    const first = gaps[0];
    return [
      `${options!.form === "areas" ? "Stacked areas" : "Lines"} from ${spanText(from, 0)} to ${spanText(to, 0)}, with a value for each ${stepText(step)}.`,
      ...lines,
      ...(first ? [`There are no values from ${spanText(from + first[0] * step, 0)} to ${spanText(from + (first[1] + 1) * step, 0)}${gaps.length > 1 ? `, and in ${gaps.length - 1} more gap${gaps.length > 2 ? "s" : ""}` : ""}.`] : []),
      "The button Table shows all values.",
    ].join(" ");
  }

  private drawTable(): void {
    const { options, data, length, table } = this;
    const { from, step, values } = data!;
    table.setAttribute("aria-label", `${options!.title}: all values`);
    const all = html("table", "chart-rows");
    // Not a <caption>, which is as wide as the table and so cut off on a phone.
    const caption = html("p", "chart-caption", `A value for each ${stepText(step)}, the latest first. Times are those of ${zoneName()}.`);
    const head = html("tr", "chart-row");
    head.append(...["Time", ...options!.series.map(({ label }) => label)].map((text, at) => {
      const cell = html("th", at === 0 ? "chart-cell is-time" : "chart-cell is-number");
      cell.scope = "col";
      cell.append(html("bdi", "", text));
      return cell;
    }));
    const top = html("thead", "chart-rows-head");
    top.append(head);
    const body = html("tbody", "");
    const row = (time: string) => {
      const row = html("tr", "chart-row");
      const cell = html("th", "chart-cell is-time", time);
      cell.scope = "row";
      row.append(cell);
      body.append(row);
      return row;
    };
    const has = known(values, length);
    for (let at = length - 1; at >= 0; at--) {
      if (has[at]) {
        row(spanText(from + at * step, step)).append(...options!.series.map((_, series) => html("td", "chart-cell is-number", this.words(values[series]![at]))));
        continue;
      }
      // One row for the whole gap.
      const last = at;
      while (at > 0 && !has[at - 1]) {
        at--;
      }
      const cell = html("td", "chart-cell chart-cell-gap", "no values");
      cell.colSpan = options!.series.length;
      row(spanText(from + at * step, (last - at + 1) * step)).append(cell);
    }
    all.append(top, body);
    table.replaceChildren(caption, all);
  }
}

/** A line without axes, for the row of a table that also has the number. `highest` is the top of all lines that are to be compared. */
export function smallLine(values: Values, highest: number): SVGElement {
  const [width, height] = [120, 24];
  const step = width / Math.max(values.length, 1);
  const picture = svg("svg", "chart-small", { width, height, viewBox: `0 0 ${width} ${height}`, "aria-hidden": "true", focusable: "false" });
  const places = { x: (at: number) => (at + 0.5) * step, y: (value: number) => height - 2 - (highest > 0 ? value / highest : 0) * (height - 4), step };
  picture.append(
    svg("path", "chart-area is-1", { d: areaOf(values, undefined, places) }),
    svg("path", "chart-line is-1", { d: lineOf(values, places) }),
  );
  return picture;
}

function html<Name extends keyof HTMLElementTagNameMap>(name: Name, className: string, text = ""): HTMLElementTagNameMap[Name] {
  const element = document.createElement(name);
  if (className) {
    element.className = className;
  }
  element.textContent = text;
  return element;
}

function svg(name: string, className: string, attributes: Readonly<Record<string, string | number>> = {}, text = ""): SVGElement {
  const element = document.createElementNS("http://www.w3.org/2000/svg", name);
  element.setAttribute("class", className);
  for (const [name, value] of Object.entries(attributes)) {
    element.setAttribute(name, String(value));
  }
  element.textContent = text;
  return element;
}
