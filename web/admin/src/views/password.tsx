import { useId, useLayoutEffect, useRef, useState } from "preact/hooks";
import { ApiError, unreachable } from "../logic/api";
import { makePassword } from "../logic/password";
import { Field } from "./field";

/** The password that somebody typed, or undefined if the page is to make one up when it is sent. */
export type ChosenPassword = string | undefined;

/** Lets the page make up a password, or takes a typed one. The value stays in the state of the page and goes nowhere else. */
export function PasswordChoice({ value, error, onChange }: { value: ChosenPassword; error?: string | undefined; onChange: (value: ChosenPassword) => void }) {
  const name = useId();
  return (
    <fieldset class="secret-choice">
      <legend class="form-label secret-title">Password</legend>
      <label class="secret-option"><input type="radio" name={name} checked={value === undefined} onChange={() => onChange(undefined)} /> Make up a strong one, and show it once</label>
      <label class="secret-option"><input type="radio" name={name} checked={value !== undefined} onChange={() => onChange("")} /> Type one</label>
      {value !== undefined && (
        <Field label="The password" error={error} hint="It is not shown again.">
          {(input) => <input {...input} type="password" autocomplete="new-password" value={value} onInput={(event) => onChange(event.currentTarget.value)} />}
        </Field>
      )}
    </fieldset>
  );
}

/** Sends a password, typed or made up now. A made-up one goes to gonn once, and is returned to be shown only when gonn has taken it. */
export async function sendPassword(chosen: ChosenPassword, send: (password: string) => Promise<boolean>): Promise<{ done: boolean; made?: string }> {
  const password = chosen ?? makePassword();
  try {
    const done = await send(password);
    return done && chosen === undefined ? { done, made: password } : { done };
  } catch (error) {
    if (chosen === undefined && unreachable(error)) {
      const { status, code, message } = error as ApiError;
      throw new ApiError(status, code, `${message} The password that was made up is lost. If gonn has it already, set another one.`);
    }
    throw error;
  }
}

/** Shows a password that was made up, until `onHide` or until the page is left. Nothing can show it again. */
export function ShownPassword({ name, password, onHide }: { name: string; password: string; onHide: () => void }) {
  const place = useRef<HTMLElement>(null);
  const [copied, setCopied] = useState("");
  // The button that was pressed may be gone.
  useLayoutEffect(() => place.current!.focus(), [password]);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(password);
      setCopied("Copied.");
    } catch {
      setCopied("The browser does not allow that. Select the password and copy it.");
    }
  };
  return (
    <section ref={place} class="notice secret" tabIndex={-1} aria-labelledby="secret-title">
      <h2 id="secret-title" class="notice-title">The new password of <bdi>{name}</bdi></h2>
      <p class="secret-text"><code class="secret-value" translate={false}>{password}</code></p>
      <p class="secret-text">Pass it on now. It is shown only this once: gonn keeps no password that it could show.</p>
      <p class="secret-actions">
        <button type="button" class="button is-main" onClick={() => void copy()}>Copy</button>
        <button type="button" class="button is-framed" onClick={onHide}>Hide it</button>
        <span class="quiet" role="status">{copied}</span>
      </p>
    </section>
  );
}
