// From a key event to the name of a key, whatever the keyboard.

export interface KeyPress {
  readonly key: string;
  readonly code: string;
  readonly shift: boolean;
  readonly ctrl: boolean;
  readonly meta: boolean;
  readonly alt: boolean;
  readonly repeat: boolean;
  readonly caps: boolean;
}

/**
 * The printed character, or a name such as `ArrowUp`. Letters are upper case
 * with Shift and lower case without, so Caps Lock changes nothing. A key
 * without a Latin letter counts as the letter at its place on a US keyboard.
 * A combination with Ctrl, Cmd or Alt belongs to the browser, but for undo.
 */
export function keyName(press: KeyPress): string | undefined {
  let { key } = press;
  if (/^\p{L}$/u.test(key) && !/^\p{Script=Latin}$/u.test(key)) {
    const place = /^Key([A-Z])$/.exec(press.code);
    if (!place) {
      return undefined;
    }
    key = place[1]!;
  }
  if (press.ctrl || press.meta || press.alt) {
    const undo = key.toLowerCase() === "z" && press.ctrl !== press.meta && !press.alt && !press.shift;
    return undo ? "Undo" : undefined;
  }
  if (/^[a-z]$/i.test(key)) {
    return press.shift ? key.toUpperCase() : key.toLowerCase();
  }
  const named = key === " " ? "Space" : key;
  return press.shift && (named === "Space" || named.startsWith("Arrow")) ? `Shift+${named}` : named;
}

/** Whether WCAG 2.1.4 counts the key: a letter, digit or sign by itself. */
export function isSingle(name: string): boolean {
  return [...name].length === 1;
}
