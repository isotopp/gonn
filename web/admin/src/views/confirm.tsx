import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { Dialog } from "../../../shared/views/dialog";
import { Field } from "./field";
import { Problem } from "./problem";

export interface ConfirmProps {
  /** The question, such as "Remove local.test?". */
  readonly title: string;
  /** What the button does, such as "Remove the group". */
  readonly action: string;
  /** What will be lost. A string is shown with its lines, so it can be the daemon's own words. */
  readonly children: ComponentChildren;
  /** For what cannot be undone: the name of the thing, which has to be typed first. */
  readonly name?: string;
  /** Does it. If it fails, the dialog stays and says why. If the result is false, as that of Edit.change for a thing that has changed, nothing was done and the page says why. */
  onConfirm(): Promise<unknown>;
  /** The dialog is to go: it was done, or not. */
  onClose(done: boolean): void;
}

/** Asks before something is lost. The focus begins on the button that changes nothing, or in the field for the name. */
export function Confirm({ title, action, children, name, onConfirm, onClose }: ConfirmProps) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [typed, setTyped] = useState("");
  const gone = useRef(false);
  useEffect(() => () => {
    gone.current = true;
  }, []);
  const confirm = async () => {
    if (busy) {
      return;
    }
    setBusy(true);
    setError(undefined);
    let done: boolean;
    try {
      done = (await onConfirm()) !== false;
    } catch (reason) {
      if (!gone.current) {
        setBusy(false);
        setError(reason);
      }
      return;
    }
    if (!gone.current) {
      onClose(done);
    }
    // The dialog may have gone with the thing that it was about. Then nothing has the focus,
    // unless the user has gone on to something else.
    if (done && (!gone.current || document.activeElement === document.body)) {
      focusHeading();
    }
  };
  return (
    <Dialog id="confirm" title={title} onClose={() => onClose(false)}>
      <div class="dialog-text confirm-text"><bdi>{children}</bdi></div>
      {name !== undefined && (
        <Field label={<>Type <bdi class="confirm-name">{name}</bdi> to confirm</>}>
          {(input) => <input {...input} autofocus autocomplete="off" autocapitalize="none" spellcheck={false} value={typed} onInput={(event) => setTyped(event.currentTarget.value)} />}
        </Field>
      )}
      <Problem error={error} />
      <p class="dialog-actions">
        <button class="button is-main" autofocus={name === undefined} onClick={() => onClose(false)}>Cancel</button>
        <button class="button is-framed is-danger" aria-disabled={busy} disabled={name !== undefined && typed.trim() !== name} onClick={() => void confirm()}>{busy ? "Working…" : action}</button>
      </p>
    </Dialog>
  );
}

/**
 * What the user pressed may be gone with the thing it was about, and the focus with it. It
 * goes to the title, or to what became of it if the page says that (views/outcome.tsx):
 * that one asks for the focus too, and either may come last.
 */
export function focusHeading(): void {
  setTimeout(() => (document.querySelector<HTMLElement>(".outcome") ?? document.getElementById("title"))?.focus());
}
