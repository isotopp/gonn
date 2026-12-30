const units = [["day", 86_400], ["hour", 3_600], ["minute", 60], ["second", 1]] as const;

/** A time span in its two largest units, such as "3 days 4 hours". */
export function duration(seconds: number): string {
  const at = units.findIndex(([, size]) => seconds >= size);
  if (at < 0) {
    return "0 seconds";
  }
  let rest = Math.floor(seconds);
  return units.slice(at, at + 2).map(([name, size]) => {
    const count = Math.floor(rest / size);
    rest %= size;
    return count > 0 ? `${count} ${name}${count === 1 ? "" : "s"}` : "";
  }).filter(Boolean).join(" ");
}

/** The time of day, with the date if it is another day than `now`. */
export function clock(time: number, now: number): string {
  const [date, today] = [new Date(time), new Date(now)];
  const text = date.toLocaleTimeString("en-GB");
  return date.toDateString() === today.toDateString() ? text : `${date.toLocaleDateString("en-GB", { dateStyle: "medium" })}, ${text}`;
}
