// Shows a view in happy-dom, for the tests of views and pages.

import { render, type ComponentChildren } from "preact";
import { act } from "preact/test-utils";
import { settled, testApp } from "../logic/testing";
import { pages as realPages } from "../pages";
import type { Page } from "../logic/pages";
import { AppView } from "./app";

let root: HTMLElement | undefined;

/** To be called after each test. */
export function cleanUp(): void {
  if (root) {
    act(() => render(null, root!));
    root.remove();
    root = undefined;
  }
}

/** Shows a part of a page. The result finds one element in it. */
export async function show(view: ComponentChildren): Promise<Shown> {
  if (!root) {
    root = document.createElement("div");
    document.body.append(root);
  }
  const all = shown(root);
  await all.wait(() => render(view, root!));
  return all;
}

/** Shows the whole app at an address, with a gonn that has these answers. */
export async function showApp(answers: Parameters<typeof testApp>[0] = {}, hash = "", pages: readonly Page[] = realPages) {
  const test = testApp(answers, hash);
  await show(<AppView app={test.app} pages={pages} host="localhost:8443" />);
  const all = shown(root!);
  await all.wait(() => test.app.start());
  return { ...test, ...all };
}

export interface Shown {
  readonly root: HTMLElement;
  /** The first element for a selector; an error if there is none. */
  one<E extends HTMLElement = HTMLElement>(selector: string): E;
  all(selector: string): HTMLElement[];
  /** The button or link with this text. */
  press(text: string): Promise<void>;
  type(selector: string, value: string): Promise<void>;
  /** Runs something that changes what is shown, and waits for that. */
  wait(work?: () => unknown): Promise<void>;
}

function shown(root: HTMLElement): Shown {
  const wait = async (work?: () => unknown) => {
    await act(async () => {
      await work?.();
      await settled();
    });
    // What was drawn then may have asked for more, and what that drew too.
    for (let round = 0; round < 3; round++) {
      await act(settled);
    }
  };
  const all = (selector: string) => [...root.querySelectorAll<HTMLElement>(selector)];
  return {
    root, all, wait,
    one: <E extends HTMLElement>(selector: string) => {
      const found = root.querySelector<E>(selector);
      if (!found) {
        throw new Error(`There is no ${selector} in ${root.textContent}`);
      }
      return found;
    },
    press: (text) => {
      const found = all("button, a").find((element) => element.textContent === text);
      if (!found) {
        throw new Error(`There is no button or link "${text}" in ${root.textContent}`);
      }
      return wait(() => found.click());
    },
    type: (selector, value) => wait(() => {
      const field = root.querySelector<HTMLInputElement>(selector)!;
      field.value = value;
      field.dispatchEvent(new Event("input", { bubbles: true }));
    }),
  };
}
