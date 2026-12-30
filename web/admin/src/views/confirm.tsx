import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { Dialog } from "../../../shared/views/dialog";
import { Problem } from "./problem";

export interface ConfirmProps {
  /** The question, such as "Remove local.test?". */
  readonly title: string;
  /** What the button does, such as "Remove the group". */
  readonly action: string;
  /** What will be lost. A string is shown with its lines, so it can be the daemon's own words. */
  readonly children: ComponentChildren;
  /** Does it. If it fails, the dialog stays and says why. */
  onConfirm(): Promise<unknown>;
  /** The dialog is to go: it was done, or not wanted. */
  onClose(done: boolean): void;
}

/** Asks before something is lost. The focus begins on the button that changes nothing. */
export function Confirm({ title, action, children, onConfirm, onClose }: ConfirmProps) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const gone = useRef(false);
  useEffect(() => () => {
    gone.current = true;
  }, []);
  const confirm = async () => {
    setBusy(true);
    setError(undefined);
    try {
      await onConfirm();
    } catch (reason) {
      if (!gone.current) {
        setBusy(false);
        setError(reason);
      }
      return;
    }
    if (!gone.current) {
      onClose(true);
      focusHeading();
    }
  };
  return (
    <Dialog id="confirm" title={title} onClose={() => onClose(false)}>
      <div class="dialog-text confirm-text"><bdi>{children}</bdi></div>
      <Problem error={error} />
      <p class="dialog-actions">
        <button class="button is-main" autofocus onClick={() => onClose(false)}>Cancel</button>
        <button class="button is-framed is-danger" disabled={busy} onClick={() => void confirm()}>{busy ? "Working…" : action}</button>
      </p>
    </Dialog>
  );
}

/** What the user pressed may be gone with the thing it was about, and the focus with it. */
function focusHeading(): void {
  setTimeout(() => document.getElementById("title")?.focus());
}
