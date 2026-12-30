import { useLayoutEffect, useRef } from "preact/hooks";
import type { App } from "../logic/app";
import type { PopupAt } from "../logic/popup";
import { texts } from "../logic/texts";
import { Dialog } from "../../../shared/views/dialog";

/** Where the pointer asked for the menu. Without it, the menu is at the row of the cursor. */
let asked: { readonly x: number; readonly y: number } | undefined;

export function openPopup(app: App, popup: PopupAt, event: MouseEvent): void {
  event.preventDefault();
  event.stopPropagation();
  asked = event.clientX || event.clientY ? { x: event.clientX, y: event.clientY } : undefined;
  app.openPopup(popup);
}

/** The button at the end of a row. Its menu opens with a right click on the row too. */
export function PopupButton({ app, popup, name }: { app: App; popup: PopupAt; name: string }) {
  return (
    <button class="popup-button" tabIndex={-1} aria-haspopup="dialog" aria-label={texts.actionsFor(name)} title={texts.actionsFor(name)} onClick={(event) => openPopup(app, popup, event)}>
      <span aria-hidden="true">⋯</span>
    </button>
  );
}

export function PopupView({ app }: { app: App }) {
  const list = useRef<HTMLUListElement>(null);
  // After the dialog was opened, which is when its size is known.
  useLayoutEffect(() => {
    const dialog = list.current!.closest("dialog")!;
    const row = document.querySelector(".is-current, [data-group][tabindex='0']")?.getBoundingClientRect();
    const { x, y } = asked ?? { x: (row?.left ?? 0) + (row?.width ?? 0) / 4, y: row?.bottom ?? 0 };
    asked = undefined;
    const { width, height } = dialog.getBoundingClientRect();
    dialog.style.setProperty("--popup-x", `${Math.round(Math.max(0, Math.min(x, innerWidth - width)))}px`);
    dialog.style.setProperty("--popup-y", `${Math.round(Math.max(0, Math.min(y, innerHeight - height)))}px`);
    list.current!.querySelector("button")?.focus();
  }, []);
  const move = (event: KeyboardEvent) => {
    const by = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (by) {
      event.preventDefault();
      const items = [...list.current!.querySelectorAll("button")];
      items[(items.indexOf(document.activeElement as HTMLButtonElement) + by + items.length) % items.length]?.focus();
    }
  };
  return (
    <Dialog id="popup" class="popup" title={app.popupTitle} onClose={() => app.closeDialog()}>
      <ul ref={list} class="popup-items" onKeyDown={move}>
        {app.popupItems.map(({ label, run }) => (
          <li key={label}><button class="popup-item" onClick={run}>{label}</button></li>
        ))}
      </ul>
    </Dialog>
  );
}
