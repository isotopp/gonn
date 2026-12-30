import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

/** What the input of a Field needs, to be spread into it. */
export interface FieldInput {
  readonly id: string;
  readonly class: string;
  readonly "aria-describedby": string | undefined;
  readonly "aria-invalid": true | undefined;
}

/**
 * A label, an input, select or textarea, and what helps with it. An error takes no
 * place of the hint, since the hint may say how to do it right. `below` comes last.
 *
 *     <Field label="Group" hint="Such as local.test" error={wrong}>
 *       {(input) => <input {...input} value={name} onInput={…} />}
 *     </Field>
 */
export function Field({ label, hint, error, below, children }: { label: ComponentChildren; hint?: string; error?: string | undefined; below?: ComponentChildren; children: (input: FieldInput) => ComponentChildren }) {
  const id = useId();
  const [hintId, errorId] = [`${id}-hint`, `${id}-error`];
  return (
    <div class="form-field">
      <label class="form-label" for={id}>{label}</label>
      {children({
        id, class: "field form-input",
        "aria-describedby": [hint && hintId, error && errorId].filter(Boolean).join(" ") || undefined,
        "aria-invalid": error ? true : undefined,
      })}
      {hint && <p id={hintId} class="form-hint quiet">{hint}</p>}
      <p id={errorId} class="form-error error" role="alert"><bdi>{error}</bdi></p>
      {below}
    </div>
  );
}

/** One of a few, each of which is shown. */
export function Choice<T extends string>({ legend, value, options, onChange }: {
  legend: string; value: T; options: readonly (readonly [T, string])[]; onChange: (value: T) => void;
}) {
  const name = useId();
  return (
    <fieldset class="secret-choice">
      <legend class="form-label secret-title">{legend}</legend>
      {options.map(([option, label]) => (
        <label key={option} class="secret-option"><input type="radio" name={name} checked={value === option} onChange={() => onChange(option)} /> {label}</label>
      ))}
    </fieldset>
  );
}
