// What the views share.

import { withNotice } from "./connection";

export function element<T extends HTMLElement>(id: string): T {
  const found = document.getElementById(id);
  if (!found) {
    throw new Error(`Missing application element ${id}`);
  }
  return found as T;
}

/** Shows what the app is doing, and more if the server lets it wait, as long as `wanted`. */
export function working<T>(target: HTMLElement, text: string, work: Promise<T>, wanted = () => true): Promise<T> {
  status(target, text);
  return withNotice(work, () => {
    if (wanted()) {
      status(target, `${text} The server is busy, or slows down logins after failed ones. This can take a minute.`);
    }
  });
}

export function status(target: HTMLElement, text: string, error = false): void {
  target.textContent = text;
  target.dataset.tone = error ? "error" : "normal";
  target.hidden = text === "";
}
