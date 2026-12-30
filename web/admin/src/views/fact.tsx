import type { ComponentChildren } from "preact";

/** A line in a <dl class="facts">, with a hint below the name. A text is isolated in its direction. */
export function Fact({ name, hint, value }: { name: string; hint?: string | undefined; value: ComponentChildren }) {
  return (
    <div class="fact">
      <dt class="fact-name">{name}{hint && <span class="fact-hint quiet">{hint}</span>}</dt>
      <dd class="fact-value">{typeof value === "string" ? <bdi>{value}</bdi> : value}</dd>
    </div>
  );
}
