// The shapes of a chart as path data for SVG. It knows nothing of the page.

/** A value for each step of time, or null where there is none. */
export type Values = readonly (number | null)[];

/** The places of the values that stand beside each other without a gap: from the first of them to the last. */
export function runsOf(values: Values): (readonly [number, number])[] {
  const runs: [number, number][] = [];
  for (const [at, value] of values.entries()) {
    const last = runs.at(-1);
    if (value === null) {
      continue;
    }
    if (last && last[1] === at - 1) {
      last[1] = at;
    } else {
      runs.push([at, at]);
    }
  }
  return runs;
}

/** Whether there is a value of any series, for each step. */
export function known(series: readonly Values[], length: number): boolean[] {
  return Array.from({ length }, (_, at) => series.some((values) => values[at] != null));
}

/** The sum of the series up to each one. One without a value counts nothing where another has one. */
export function stacked(series: readonly Values[], length: number): (number | null)[][] {
  const some = known(series, length);
  const sum = some.map((some): number | null => (some ? 0 : null));
  return series.map((values) => sum.map((before, at) => (before === null ? null : (sum[at] = before + (values[at] ?? 0)))));
}

export interface Places {
  /** Where the middle of a step is. */
  x(at: number): number;
  y(value: number): number;
  /** The width of a step. */
  readonly step: number;
}

const point = (x: number, y: number) => `${x.toFixed(1)} ${y.toFixed(1)}`;

/** Lines through values beside each other. A single one is as long as its step, so that it can be seen. */
export function lineOf(values: Values, { x, y, step }: Places): string {
  return runsOf(values).map(([first, last]) => {
    if (first === last) {
      const [half, height] = [Math.max(step / 2, 1.5), y(values[first]!)];
      return `M${point(x(first) - half, height)}L${point(x(first) + half, height)}`;
    }
    return `M${values.slice(first, last + 1).map((value, i) => point(x(first + i), y(value!))).join("L")}`;
  }).join("");
}

/** The area between two lines that have their values at the same places. It is a step wide around each value, so that single ones can be seen. */
export function areaOf(upper: Values, lower: Values | undefined, { x, y, step }: Places): string {
  return runsOf(upper).map(([first, last]) => {
    const edge = (values: Values | undefined) => {
      const points = Array.from({ length: last - first + 1 }, (_, i) => [x(first + i), y(values?.[first + i] ?? 0)] as const);
      const [begin, end] = [points[0]!, points.at(-1)!];
      return [[begin[0] - step / 2, begin[1]] as const, ...points, [end[0] + step / 2, end[1]] as const];
    };
    const outline = [...edge(upper), ...edge(lower).reverse()];
    return `M${outline.map(([x, y]) => point(x, y)).join("L")}Z`;
  }).join("");
}
