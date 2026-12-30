import type { ComponentChildren } from "preact";
import { useLayoutEffect, useRef } from "preact/hooks";
import { classes } from "./classes";

/** The browser keeps the focus inside, closes it on Escape and gives the focus back. */
export function Dialog({ id, class: name, title, onClose, children }: { id: string; class?: string; title: string; onClose: () => void; children: ComponentChildren }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const shown = useRef(true);
  useLayoutEffect(() => {
    const element = dialog.current!;
    element.showModal();
    return () => {
      shown.current = false;
      element.close();
    };
  }, []);
  return (
    <dialog ref={dialog} id={id} class={classes("dialog", name)} aria-labelledby="dialog-title"
      // The event also comes after the app took the dialog away. It must not close the next one.
      onClose={() => shown.current && onClose()}
      onClick={(event) => event.target === dialog.current && onClose()}>
      <div class="dialog-content">
        <header class="dialog-header">
          <h2 id="dialog-title" class="dialog-title"><bdi>{title}</bdi></h2>
          <button class="button is-framed" onClick={onClose}>Close</button>
        </header>
        {children}
      </div>
    </dialog>
  );
}
