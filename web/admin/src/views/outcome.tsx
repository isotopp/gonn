import type { ComponentChildren } from "preact";
import { useLayoutEffect, useRef } from "preact/hooks";

/** Says what became of something that the user did. It gets the focus, also after a dialog, which gives that back to its button when it closes. */
export function OutcomeNotice({ title, about, children }: { title: string; about: unknown; children?: ComponentChildren }) {
  const notice = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    // After what Confirm does with the focus.
    const timer = setTimeout(() => setTimeout(() => notice.current?.focus()));
    return () => clearTimeout(timer);
  }, [about]);
  return (
    <section ref={notice} class="notice outcome" tabIndex={-1} aria-labelledby="outcome-title">
      <h2 id="outcome-title" class="notice-title">{title}</h2>
      {children}
    </section>
  );
}
