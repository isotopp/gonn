// Keys without Ctrl, Alt or Cmd that a page takes as commands. They can be switched off,
// since who speaks to the browser presses them by accident.

const storageKey = "gonn-admin-single-keys";

/** Whether this browser wants such keys. One that keeps nothing has them on. */
export function singleKeys(): boolean {
  try {
    return localStorage.getItem(storageKey) !== "off";
  } catch {
    return true;
  }
}

export function keepSingleKeys(on: boolean): void {
  try {
    if (on) {
      localStorage.removeItem(storageKey);
    } else {
      localStorage.setItem(storageKey, "off");
    }
  } catch {
    // It holds until the page is left.
  }
}

/** The kinds of inputs that take no text. A letter means nothing to them. */
const noText = ["checkbox", "radio", "button", "submit", "reset"];

/**
 * The key of an event, such as "c" or "Enter", or undefined if it is not for the page: with
 * a modifier, held down, in a field, or while a dialog is open. Enter on a link, a button or
 * something else that takes the focus belongs to that, but for a heading that got it from
 * the page.
 */
export function commandKey(event: KeyboardEvent): string | undefined {
  const { key, target } = event;
  if (event.defaultPrevented || event.repeat || event.isComposing || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) {
    return undefined;
  }
  const element = target instanceof Element ? target : undefined;
  if (document.querySelector("dialog[open]") || element?.closest("textarea, select, [contenteditable]")) {
    return undefined;
  }
  if (element instanceof HTMLInputElement && !noText.includes(element.type)) {
    return undefined;
  }
  if (key === "Enter") {
    return element?.closest("a, button, input, summary, [tabindex='0']") ? undefined : key;
  }
  // On a keyboard without Latin letters, the place of the key counts.
  const letter = /^[ -~]/.test(key) ? key : /^Key([A-Z])$/.exec(event.code)?.[1] ?? key;
  return letter.toLowerCase(); // Caps Lock changes nothing.
}
