// Times in the zone of the browser.

/** The day, such as "Wednesday 30 December 2026". */
export function dayOf(time: Date): string {
  return time.toLocaleDateString("en-GB", { weekday: "long", day: "numeric", month: "long", year: "numeric" }).replace(",", "");
}

/** The time of day to the second. */
export function timeOf(time: Date): string {
  return time.toLocaleTimeString("en-GB");
}

/** How far the browser's zone was from UTC at a time, such as "UTC+01:00". */
export function offsetAt(time: Date): string {
  const minutes = -time.getTimezoneOffset();
  const two = (value: number) => String(Math.floor(value)).padStart(2, "0");
  return `UTC${minutes < 0 ? "-" : "+"}${two(Math.abs(minutes) / 60)}:${two(Math.abs(minutes) % 60)}`;
}

/** The name of the browser's zone, such as "Europe/Berlin", with its present distance from UTC. */
export function zone(now: Date): string {
  const name = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return name ? `${name}, now ${offsetAt(now)}` : offsetAt(now);
}

/** The value of a field for a date and time, from a time in UTC. It is "" for one that is none. */
export function toField(utc: string): string {
  const time = new Date(utc);
  if (Number.isNaN(time.getTime())) {
    return "";
  }
  const two = (value: number) => String(value).padStart(2, "0");
  return `${time.getFullYear()}-${two(time.getMonth() + 1)}-${two(time.getDate())}T${two(time.getHours())}:${two(time.getMinutes())}`;
}

/** The time in UTC for the value of such a field, or undefined while its year is not typed to the end. */
export function fromField(value: string): string | undefined {
  if (value === "") {
    return "";
  }
  const time = new Date(value);
  const year = time.getFullYear();
  return year >= 2000 && year <= 9998 ? `${time.toISOString().slice(0, 16)}Z` : undefined;
}
