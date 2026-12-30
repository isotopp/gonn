import type { ComponentChildren } from "preact";

/** A line in a <dl class="facts">. A text is isolated in its direction. */
export function Fact({ name, value }: { name: string; value: ComponentChildren }) {
  return (
    <div class="fact">
      <dt class="fact-name">{name}</dt>
      <dd class="fact-value">{typeof value === "string" ? <bdi>{value}</bdi> : value}</dd>
    </div>
  );
}
