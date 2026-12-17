import { useLayoutEffect, useRef } from "preact/hooks";
import type { App, State } from "../logic/app";
import { keyOf, loadLater, openLater } from "../logic/later";
import { texts } from "../logic/texts";
import { ageInWords, age, fullDate } from "../logic/time";
import { useCursor } from "./groups";
import { openPopup, PopupButton } from "./popup";

/** What the reader kept for later, over all groups. */
export function LaterView({ app, state }: { app: App; state: State }) {
  const { later, laterProblem } = state;
  const articles = later?.articles ?? [];
  const list = useCursor(state.cursor, articles.map(keyOf).join());
  const home = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (state.cursor === undefined) {
      home.current?.focus();
    }
  }, [state.cursor]);
  const current = state.cursor ?? (articles[0] && keyOf(articles[0]));
  const now = Date.now();
  return (
    <div ref={home} class="page" role="group" aria-labelledby="title" tabIndex={-1} data-home>
      <div role="status">
        {laterProblem ? (
          <p class="kept-note">
            <span class="error">{laterProblem}</span>{" "}
            <button class="button is-framed" onClick={() => void loadLater(app)}>{texts.tryAgain}</button>
          </p>
        ) : !later ? <p class="kept-note quiet">{texts.starting}</p> : articles.length === 0 && <p class="kept-note">{texts.laterEmpty}</p>}
      </div>
      <ul ref={list} id="kept" class="groups" aria-label={texts.laterTitle}>
        {articles.map((article, at) => (
          <li key={keyOf(article)} class="group kept" onContextMenu={(event) => openPopup(app, { kind: "later", at }, event)} onFocusIn={() => app.setCursor(keyOf(article))}>
            <button data-group={keyOf(article)} tabIndex={keyOf(article) === current ? 0 : -1} class="group-open" onClick={() => openLater(app, at)}>
              <span class="group-text">
                <bdi class="kept-subject">{article.subject}</bdi>
                <span class="kept-from quiet"><bdi>{article.from}</bdi> · <bdi>{article.group}</bdi></span>
              </span>
              <span class="kept-age quiet" title={fullDate(article.date)}>
                <span aria-hidden="true">{age(article.date, now)}</span>
                <span class="spoken">{ageInWords(article.date, now)}</span>
              </span>
            </button>
            <PopupButton app={app} popup={{ kind: "later", at }} name={article.subject} />
          </li>
        ))}
      </ul>
      {later?.more && <p class="kept-note quiet">{texts.laterMore(articles.length)}</p>}
    </div>
  );
}
