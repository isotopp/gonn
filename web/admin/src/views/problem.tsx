import { errorText } from "../logic/api";

/** The one way to show that something failed. It shows nothing without an error, or if the frame deals with it. */
export function Problem({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  const text = error === undefined ? "" : errorText(error);
  return text === "" ? null : (
    <div class="notice problem">
      <p class="notice-text problem-text error" role="alert"><bdi>{text}</bdi></p>
      {onRetry && <button class="button is-framed" onClick={onRetry}>Try again</button>}
    </div>
  );
}
