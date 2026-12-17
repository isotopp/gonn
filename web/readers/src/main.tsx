import { render } from "preact";
import { createApi } from "./logic/api";
import { App, type Focus } from "./logic/app";
import { AppView } from "./views/app";

const app = new App({
  api: createApi(),
  address: {
    read: () => location.hash,
    write: (hash) => history.pushState(null, "", hash),
  },
});

window.addEventListener("popstate", () => app.addressChanged());

function focus(target: EventTarget | null): Focus {
  if (target instanceof Element) {
    if (target.closest("input:not([type=checkbox]), textarea, select, [contenteditable]")) {
      return "field";
    }
    if (target.closest("button, a, input, summary")) {
      return "control";
    }
  }
  return "page";
}

window.addEventListener("keydown", (event) => {
  const { key, code, shiftKey: shift, ctrlKey: ctrl, metaKey: meta, altKey: alt, repeat } = event;
  if (!event.isComposing && app.press({ key, code, shift, ctrl, meta, alt, repeat, caps: event.getModifierState("CapsLock") }, focus(event.target))) {
    event.preventDefault();
  }
});

// After a click the focus must not stay on the button, or Space would press
// that again. A click by keyboard has no detail.
// The element with data-home has the focus of its screen.
window.addEventListener("click", (event) => {
  const active = document.activeElement;
  if (event.detail > 0 && active instanceof HTMLElement && focus(active) !== "field") {
    const home = document.querySelector<HTMLElement>("[data-home]");
    if (home) {
      home.focus({ preventScroll: true });
    } else if (focus(active) === "control") {
      active.blur();
    }
  }
});

render(<AppView app={app} />, document.getElementById("app")!);
void app.start();
