import { useLayoutEffect, useRef } from "preact/hooks";
import type { App } from "../logic/app";
import { refKey, type ArticleRef } from "../logic/shelf";
import { texts } from "../logic/texts";

export function ArticleView({ app, shown }: { app: App; shown: ArticleRef }) {
  const slot = app.slot(shown);
  const home = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    document.getElementById("main")!.scrollTop = 0;
    home.current?.focus({ preventScroll: true });
  }, [refKey(shown)]);
  useLayoutEffect(() => app.scrolled());
  return (
    <article ref={home} id="article" class="article" tabIndex={-1} data-home aria-busy={slot?.status === "loading"}>
      {slot?.status === "gone" && <p class="article-note">{texts.articleGone}</p>}
      {slot?.status === "ready" && slot.article.parts.map((part, at) => <p key={at} class="article-text"><bdi>{part.text}</bdi></p>)}
    </article>
  );
}
