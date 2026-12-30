import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { Problem } from "./problem";

/**
 * A form of its own for a part of a page, as each has its own command. `onSave`
 * returns what to say, or false if nothing was done and the page says why.
 */
export function Part({ title, action, main, busy, onBusy, onSave, onCancel, children }: {
  title: string; action: string; main?: boolean; busy: boolean; onBusy(busy: boolean): void; onSave: () => Promise<string | false>; onCancel?: () => void; children: ComponentChildren;
}) {
  const [note, setNote] = useState("");
  const [error, setError] = useState<unknown>();
  const save = async () => {
    if (busy) {
      return;
    }
    onBusy(true);
    setNote("");
    setError(undefined);
    try {
      setNote((await onSave()) || "");
    } catch (reason) {
      setError(reason);
    } finally {
      onBusy(false);
    }
  };
  return (
    <form class="account-part" aria-label={title} noValidate onInput={() => setNote("")} onSubmit={(event) => {
      event.preventDefault();
      void save();
    }}>
      <h2 class="account-title">{title}</h2>
      {children}
      <Problem error={error} />
      <p class="account-actions">
        <button class={classes("button", main ? "is-main" : "is-framed")} aria-disabled={busy}>{action}</button>
        {onCancel && <button type="button" class="button" disabled={busy} onClick={onCancel}>Cancel</button>}
        <span class="quiet" role="status">{note}</span>
      </p>
    </form>
  );
}
