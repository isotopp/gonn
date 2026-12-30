// Numbers, units and times of a chart: which steps its axes have, and the words for a
// value. It knows nothing of the page.

export type Unit = "count" | "per-second" | "bytes" | "bytes-per-second" | "seconds" | "share";

/** A size of a unit: a value divided by `of` is in it. `steps` are the good distances between two lines, below ten times the first. */
interface Size {
  readonly of: number;
  readonly name: string;
  /** Stands above the axis in place of the name at each line. */
  readonly title?: string;
  readonly steps?: readonly number[];
}

const bytes: readonly Size[] = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"].map((name, at) => ({ of: 1024 ** at, name: ` ${name}` }));

/** From small to large. */
const sizes: Readonly<Record<Unit, readonly Size[]>> = {
  "count": [{ of: 1, name: "" }],
  "per-second": [{ of: 1 / 3600, name: "/h", title: "per hour" }, { of: 1 / 60, name: "/min", title: "per minute" }, { of: 1, name: "/s", title: "per second" }],
  "bytes": bytes,
  "bytes-per-second": bytes.map(({ of, name }) => ({ of, name: `${name}/s` })),
  "seconds": [
    { of: 1e-6, name: " µs" }, { of: 1e-3, name: " ms" }, { of: 1, name: " s" },
    { of: 60, name: " min", steps: [1, 2, 5, 10, 15, 30] }, { of: 3600, name: " h", steps: [1, 2, 3, 6, 12] }, { of: 86_400, name: " days" },
  ],
  "share": [{ of: 0.01, name: " %" }],
};

/** What is used for nothing but zeros. */
const usual: Readonly<Record<Unit, number>> = { "count": 0, "per-second": 2, "bytes": 0, "bytes-per-second": 0, "seconds": 2, "share": 0 };

function sizeFor(unit: Unit, value: number): Size {
  const all = sizes[unit];
  return value === 0 ? all[usual[unit]]! : all.filter(({ of }) => Math.abs(value) >= of).at(-1) ?? all[0]!;
}

const whole = new Intl.NumberFormat("en-GB", { maximumFractionDigits: 0 });
const short = new Intl.NumberFormat("en-GB", { maximumSignificantDigits: 3 });

/**
 * A value in words, such as "12.5 MiB/s". Rates of one chart have one unit, so that they
 * can be compared: that for `highest`, the highest value of the chart.
 */
export function valueText(value: number, unit: Unit, highest = value): string {
  const { of, name } = sizeFor(unit, unit === "per-second" ? highest : value);
  const number = value / of;
  return `${Math.abs(number) >= 100 ? whole.format(number) : short.format(number)}${name}`;
}

export interface Axis {
  /** From zero up. The last one is at or above the highest value. */
  readonly lines: readonly { readonly at: number; readonly text: string }[];
  readonly top: number;
  /** The unit if it is not at each line, such as "per second", or "". */
  readonly title: string;
}

/** The lines of the axis for values from zero to `highest`, about four of them. */
export function valueAxis(highest: number, unit: Unit): Axis {
  const { of, name, title = "", steps } = sizeFor(unit, highest);
  const most = highest > 0 ? highest / of : 1;
  let step = goodStep(most / 4, steps);
  if (of === 1 && (unit === "count" || unit === "bytes")) {
    step = Math.max(step, 1); // There is no half article.
  }
  // Without the error of a division, 0.3 / 0.1 would need four steps.
  const count = Math.max(Math.ceil(most / step - 1e-9), 1);
  const compact = step * count >= 10_000;
  const [shrink, letter] = !compact ? [1, ""] : step * count >= 1e6 ? [1e6, "M"] : [1e3, "K"];
  const digits = Math.max(0, -Math.floor(Math.log10(step / shrink) + 1e-9));
  const number = new Intl.NumberFormat("en-GB", { minimumFractionDigits: digits, maximumFractionDigits: digits });
  const lines = Array.from({ length: count + 1 }, (_, i) => ({
    at: i * step * of, text: i === 0 ? "0" : `${number.format(i * step / shrink)}${letter}${title ? "" : name}`,
  }));
  return { lines, top: count * step * of, title };
}

function goodStep(least: number, steps?: readonly number[]): number {
  const found = steps?.find((step) => step >= least);
  if (found !== undefined) {
    return found;
  }
  const ten = 10 ** Math.floor(Math.log10(least));
  return [1, 2, 5, 10].map((times) => times * ten).find((step) => step >= least * (1 - 1e-9))!;
}

// Times. All are those of the browser's zone, and Unix seconds unless they are a Date.

const texts = {
  time: { hour: "2-digit", minute: "2-digit" },
  day: { day: "numeric", month: "short" },
  weekday: { weekday: "short", day: "numeric" },
  full: { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" },
} as const satisfies Record<string, Intl.DateTimeFormatOptions>;

const inWords = (at: number, form: keyof typeof texts) => new Date(at * 1000).toLocaleString("en-GB", texts[form]);

const minute = 60, hour = 3600, day = 86_400;
/** Distances between two times on the axis. Those of a day and more go by the calendar. */
const distances = [minute, 2 * minute, 5 * minute, 10 * minute, 15 * minute, 30 * minute, hour, 2 * hour, 3 * hour, 6 * hour, 12 * hour, day, 2 * day, 7 * day, 14 * day, 28 * day];

export interface TimeLine {
  readonly at: number;
  readonly text: string;
}

/** The times to name on an axis, with room for `most` of them. They are full hours, midnights and Mondays of the browser's zone. */
export function timeAxis(from: number, to: number, most: number): TimeLine[] {
  const distance = distances.find((distance) => (to - from) / distance <= most) ?? distances.at(-1)!;
  const begin = new Date(from * 1000);
  const [year, month, date] = [begin.getFullYear(), begin.getMonth(), begin.getDate()];
  const lines: TimeLine[] = [];
  // Weeks begin on a Monday.
  const firstDay = date - (distance >= 7 * day ? (begin.getDay() + 6) % 7 : 0);
  for (let i = 0; ; i++) {
    // The calendar knows the days with 23 and 25 hours.
    const at = distance >= day
      ? new Date(year, month, firstDay + i * (distance / day)).getTime() / 1000
      : new Date(year, month, date, 0, i * (distance / minute)).getTime() / 1000;
    if (at > to) {
      return lines;
    }
    // In the hour that a clock skips, two of them can be the same time.
    if (at >= from && at !== lines.at(-1)?.at) {
      const midnight = new Date(at * 1000).getHours() === 0 && new Date(at * 1000).getMinutes() === 0;
      lines.push({ at, text: inWords(at, distance >= 7 * day ? "day" : distance >= day || midnight ? "weekday" : "time") });
    }
  }
}

/** The time that a value stands for, such as "Tue 29 Dec, 14:05", or its beginning and end if it is longer than a minute. */
export function spanText(from: number, step: number): string {
  if (step <= minute) {
    return inWords(from, "full");
  }
  const to = from + step;
  const same = new Date(from * 1000).toDateString() === new Date(to * 1000 - 1).toDateString();
  return `${inWords(from, "full")} – ${inWords(to, same ? "time" : "full")}`;
}

/** A step in words, such as "5 minutes". */
export function stepText(step: number): string {
  const [count, name] = step % day === 0 ? [step / day, "day"] : step % hour === 0 ? [step / hour, "hour"] : [Math.round(step / minute), "minute"];
  return count === 1 ? `${name}` : `${count} ${name}s`;
}

/** The name of the zone whose times a chart shows. A page says it once. */
export function zoneName(): string {
  return new Intl.DateTimeFormat().resolvedOptions().timeZone || "this computer";
}
