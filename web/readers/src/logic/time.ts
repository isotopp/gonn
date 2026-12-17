// How old an article is, short for the eye and in words for the ear.

import { count } from "./texts";

const day = 24 * 60;

export function age(date: string, now: number): string {
  const minutes = Math.floor((now - Date.parse(date)) / 60_000);
  if (Number.isNaN(minutes)) {
    return "";
  }
  if (minutes < 1) {
    return "now";
  }
  if (minutes < 60) {
    return `${minutes}m`;
  }
  if (minutes < day) {
    return `${Math.floor(minutes / 60)}h`;
  }
  if (minutes < 100 * day) {
    return `${Math.floor(minutes / day)}d`;
  }
  return String(new Date(date).getFullYear());
}

export function ageInWords(date: string, now: number): string {
  const text = age(date, now);
  const words = { m: "minute", h: "hour", d: "day" }[text.slice(-1)];
  return words && /^\d/.test(text) ? `${count(parseInt(text, 10), words)} ago` : text;
}

export function dayOf(date: string): string {
  return new Date(date).toLocaleDateString("en-GB", { dateStyle: "long" });
}

export function fullDate(date: string): string {
  const time = new Date(date);
  return Number.isNaN(time.getTime()) ? "" : time.toLocaleString("en-GB", { dateStyle: "full", timeStyle: "short" });
}
