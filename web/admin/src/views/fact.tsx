import type { ComponentChildren } from "preact";

/** A line in a <dl class="facts">, with a hint below the name and a note below the value. A text is isolated in its direction. */
export function Fact({ name, hint, value, note }: { name: ComponentChildren; hint?: string | undefined; value: ComponentChildren; note?: ComponentChildren }) {
  return (
    <div class="fact">
      <dt class="fact-name">{name}{hint && <span class="fact-hint quiet">{hint}</span>}</dt>
      <dd class="fact-value">
        {typeof value === "string" ? <bdi>{value}</bdi> : value}
        {note && <p class="fact-note quiet">{note}</p>}
      </dd>
    </div>
  );
}
