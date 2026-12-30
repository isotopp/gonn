import { options } from "preact";

/**
 * Takes the focus from an element before it leaves the page. If an element goes with the
 * focus, the Tab key of Firefox (162) then only moves back and forth between two places,
 * and whoever has no mouse is caught there. The app moves the focus on afterwards.
 */
export function releaseFocus(): void {
  const before = options.unmount;
  options.unmount = (vnode) => {
    before?.(vnode);
    const active = document.activeElement;
    if (active instanceof HTMLElement && typeof vnode.type === "string" && (vnode as { __e?: unknown }).__e === active) {
      // A field would report what was typed, as if somebody had left it to have that done.
      const swallow = (event: Event) => event.stopImmediatePropagation();
      window.addEventListener("change", swallow, true);
      active.blur();
      window.removeEventListener("change", swallow, true);
    }
  };
}
