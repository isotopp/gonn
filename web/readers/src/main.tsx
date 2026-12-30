import { render } from "preact";
import { releaseFocus } from "../../shared/views/leave";
import { createApi } from "./logic/api";
import { App, type Focus } from "./logic/app";
import { AppView } from "./views/app";
// In this order: each comes before those that build on it.
import "../../shared/styles/theme.css";
import "../../shared/styles/controls.css";
import "./styles/app.css";

// Space leaves two lines of the last screen on top.
const scroller = () => document.getElementById("main")!;
const lineHeight = () => parseFloat(getComputedStyle(scroller()).lineHeight);
const below = () => scroller().scrollHeight - scroller().clientHeight - scroller().scrollTop;

const draftKey = "gonn-readers-draft";

const app = new App({
  open: (url) => void window.open(url, "_blank", "noopener,noreferrer"),
  mail: (url) => void (location.href = url),
  drafts: {
    read: () => {
      try {
        return localStorage.getItem(draftKey) ?? undefined;
      } catch {
        return undefined; // The reader allows no storage.
      }
    },
    write: (text) => {
      try {
        if (text === undefined) {
          localStorage.removeItem(draftKey);
        } else {
          localStorage.setItem(draftKey, text);
        }
        return true;
      } catch {
        return false;
      }
    },
  },
  page: {
    more: () => below() > 4,
    forward: () => scroller().scrollBy({ top: scroller().clientHeight - 2 * lineHeight(), behavior: "instant" }),
    backward: () => {
      const moves = scroller().scrollTop > 0;
      scroller().scrollBy({ top: 2 * lineHeight() - scroller().clientHeight, behavior: "instant" });
      return moves;
    },
    line: (by) => scroller().scrollBy({ top: 2 * by * lineHeight(), behavior: "instant" }),
  },
  onMessage: () => document.querySelector(".message-box:hover, .message-box:focus-within") !== null,
  sleep: (milliseconds) => new Promise((done) => setTimeout(done, milliseconds)),
  api: createApi(),
  address: {
    read: () => location.hash,
    write: (hash) => history.pushState(null, "", hash),
    replace: (hash) => history.replaceState(null, "", hash),
    back: () => history.back(),
    remember: (state) => {
      try {
        history.replaceState(state, "");
      } catch {
        // Too many changes in a short time: the entry keeps the one before.
      }
    },
    recall: () => history.state as unknown,
  },
});

// The style sheet has the same width.
const narrow = matchMedia("(max-width: 40em)");
narrow.addEventListener("change", () => app.setNarrow(narrow.matches));
app.setNarrow(narrow.matches);

window.addEventListener("storage", (event) => (event.key === draftKey || event.key === null) && app.draftChanged());
window.addEventListener("popstate", () => app.addressChanged());

window.addEventListener("online", () => app.tryAgain());
// Two windows can both be visible, so the focus counts as well.
const look = () => (document.hidden || !document.hasFocus() ? app.hidden() : app.shownAgain());
document.addEventListener("visibilitychange", look);
window.addEventListener("blur", look);
window.addEventListener("focus", look);
look();
window.addEventListener("pagehide", () => app.closing());
// The browser may bring the page back as it was, with requests that ended.
window.addEventListener("pageshow", (event) => {
  if (event.persisted) {
    app.hidden();
    look();
    app.tryAgain();
  }
});
// Only the reader can decide to lose what gonn does not take now.
window.addEventListener("beforeunload", (event) => app.unsent && event.preventDefault());

function focus(target: EventTarget | null): Focus {
  if (target instanceof Element) {
    if (["filter", "find", "search-subject", "search-author"].includes(target.id)) {
      return "filter";
    }
    if (target.matches("input[type=radio]")) {
      return "page"; // Its arrows choose, and Space goes on.
    }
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
  if (!event.isComposing && app.press({ key, code, shift, ctrl, meta, alt, repeat }, focus(event.target))) {
    event.preventDefault();
  }
});

// Each of these events tells whether Caps Lock is on. A Mac sends only keyup
// for the key itself when it goes off.
for (const name of ["keydown", "keyup", "mousedown"] as const) {
  window.addEventListener(name, (event: KeyboardEvent | MouseEvent) => app.setCaps(event.getModifierState("CapsLock")), true);
}

// A button does not take the focus from a mouse, so that Space goes on and a
// dialog gives the focus back to the menu or the article. Dragging needs the
// event.
window.addEventListener("mousedown", (event) => {
  const button = event.target instanceof Element && event.target.closest("button");
  if (button && !button.closest("[draggable]")) {
    event.preventDefault();
  }
});

// After a click the focus must not stay on the button, or Space would press
// that again. A click by keyboard has no detail.
// The element with data-home has the focus of its screen.
window.addEventListener("click", (event) => {
  const active = document.activeElement;
  if (event.detail > 0 && active instanceof HTMLElement && !["field", "filter"].includes(focus(active)) && !document.querySelector("dialog")) {
    const home = document.querySelector<HTMLElement>("[data-home]");
    if (home) {
      home.focus({ preventScroll: true });
    } else if (focus(active) === "control") {
      active.blur();
    }
  }
  // What was pressed may be gone now, such as "Undo" in a message.
  setTimeout(() => {
    if (document.activeElement === document.body && !document.querySelector("dialog")) {
      document.querySelector<HTMLElement>("[data-home]")?.focus({ preventScroll: true });
    }
  });
});

releaseFocus();
render(<AppView app={app} />, document.getElementById("app")!);
void app.start();
