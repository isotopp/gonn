import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { partPath, sourcePath, type Article } from "../logic/api";
import type { App, State } from "../logic/app";
import { blocksOf, headerOf, notesOf, sizeText, type Block, type Piece } from "../logic/article";
import { find } from "../logic/reading";
import { refKey, type ArticleRef } from "../logic/shelf";
import { Slots } from "../logic/slots";
import { texts } from "../logic/texts";
import { age, ageInWords, fullDate } from "../logic/time";
import { classes } from "../../../shared/views/classes";
import { CommandButton, keysOf } from "./command";

/**
 * One article. The focus is on the article itself, so that a screen reader
 * begins to read here, and the browser's own keys scroll it.
 */
export function ArticleView({ app, state, shown }: { app: App; state: State; shown: ArticleRef }) {
  const slot = app.slot(shown);
  const home = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    document.getElementById("main")!.scrollTop = 0;
    home.current?.focus({ preventScroll: true });
  }, [refKey(shown)]);
  useLayoutEffect(() => app.scrolled());

  // The menu knows enough for a heading before the article is here.
  const known = state.visit && "number" in shown ? find(state.visit, shown.number) : undefined;
  const article = slot?.status === "ready" ? slot.article : undefined;
  const kept = "number" in shown && state.place.screen === "later" ? state.later?.articles.find(({ group, number }) => group === shown.group && number === shown.number) : undefined;
  const hit = "number" in shown && state.place.screen === "search" ? state.searching.results?.hits.find(({ group, number }) => group === shown.group && number === shown.number) : undefined;
  const subject = (article && headerOf(article.headers, "Subject")) || known?.thread.subject || kept?.subject || hit?.subject || "";
  return (
    <article ref={home} id="article" class={classes("article", state.settings["fixed-width"] === true && "is-fixed-width")} tabIndex={-1} data-home aria-labelledby="article-title" aria-busy={!slot || slot.status === "loading"}>
      <header class="article-header">
        <h2 id="article-title" class="article-title"><bdi>{subject}</bdi></h2>
        {article
          ? <ByLine app={app} state={state} article={article} />
          : known && <p class="article-by quiet"><bdi class="article-author">{known.article.from}</bdi></p>}
      </header>
      {(!slot || slot.status === "loading") && <p class="article-note quiet">{texts.starting}</p>}
      {slot?.status === "gone" && <p class="article-note">{texts.articleGone}</p>}
      {slot?.status === "failed" && (
        <div class="article-note">
          <p class="error">{texts.articleFailed(slot.error.offline ? texts.offline : slot.error.message)}</p>
          <button class="button is-framed" onClick={() => void app.showArticle()}>{texts.tryAgain}</button>
        </div>
      )}
      {article && <Body key={refKey(shown)} app={app} state={state} article={article} />}
    </article>
  );
}

function ByLine({ app, state, article }: { app: App; state: State; article: Article }) {
  const date = headerOf(article.headers, "Date");
  const place = app.placeOfShown();
  const source = keysOf(app, "source");
  const others = article.groups.filter(({ group }) => group !== place?.group).map(({ group }) => group);
  const answered = article.answers?.groups.find(({ group }) => group === place?.group)?.number;
  const author = answered !== undefined && state.visit ? find(state.visit, answered)?.article.from : undefined;
  return (
    <>
      <p class="article-by quiet">
        <bdi class="article-author">{headerOf(article.headers, "From")}</bdi>
        {date && <time class="article-date" title={ageInWords(date, Date.now())}>{fullDate(date) || date} ({age(date, Date.now())})</time>}
        {others.length > 0 && <bdi class="article-groups">{texts.alsoIn(others)}</bdi>}
      </p>
      <p class="article-actions">
        {article.answers && article.answers.groups.length > 0 && (
          <CommandButton app={app} id="answered" class="button article-answers"><bdi>{texts.answers(author ?? "")}</bdi></CommandButton>
        )}
        {app.mayPost && <CommandButton app={app} id="followUp" class="button article-follow">{texts.answer}</CommandButton>}
        <CommandButton app={app} id="mailAuthor" class="button article-mail">{texts.mailAuthor}</CommandButton>
        <CommandButton app={app} id="rule" class="button article-rule" popup="dialog">{texts.hideOrSelect}</CommandButton>
        {article.canCancel && <CommandButton app={app} id="cancelArticle" class="button article-cancel" popup="dialog">{texts.cancelArticle}</CommandButton>}
        {state.narrow && <CommandButton app={app} id="later" class="button article-keep">{texts.keep}</CommandButton>}
        {state.place.screen === "search" && !state.place.thread && <CommandButton app={app} id="thread" class="button article-thread">{texts.wholeThreadShort}</CommandButton>}
        <CommandButton app={app} id="older" class="button article-older" expanded={state.older !== undefined}>{texts.older}</CommandButton>
        {place && <a class="button article-source" href={sourcePath(place.group, place.number)} target="_blank" rel="noopener noreferrer" aria-keyshortcuts={source.shortcuts}>{texts.source}{source.shown}</a>}
        <label class="article-charset quiet">
          {texts.charset}
          <select class="field" value={state.charset} onChange={(event) => app.setCharset(event.currentTarget.value)}>
            <option value="">{texts.charsetAuto}</option>
            {charsets.map((name) => <option key={name} value={name}>{name}</option>)}
          </select>
        </label>
      </p>
      {state.older && state.older.length > 0 && place && (
        <nav id="older" class="older" aria-label={texts.olderOfThread}>
          <h3 class="older-title">{texts.olderOfThread}</h3>
          <ul class="older-list">
            {state.older.map(({ number, from, date }) => (
              <li key={number}>
                <button class="button" onClick={() => app.peek({ group: place.group, number })}>
                  <bdi>{from}</bdi> <span class="quiet">{fullDate(date)}</span>
                </button>
              </li>
            ))}
          </ul>
        </nav>
      )}
    </>
  );
}

const charsets = [
  "utf-8", "windows-1252", "iso-8859-1", "iso-8859-2", "iso-8859-15", "windows-1250", "koi8-r", "koi8-u", "windows-1251",
  "iso-8859-7", "windows-1253", "windows-1255", "windows-1256", "shift_jis", "euc-jp", "iso-2022-jp", "euc-kr", "gb18030", "big5",
];

function Body({ app, state, article }: { app: App; state: State; article: Article }) {
  const blocks = blocksOf(article.parts);
  const notes = notesOf(article);
  return (
    <div class="article-body">
      {notes.bidi && <p class="article-note quiet">{texts.noteBidi}</p>}
      {notes.unknownCharsets.length > 0 && <p class="article-note quiet">{texts.noteCharset(notes.unknownCharsets)}</p>}
      {blocks.length === 0 && <p class="article-note quiet">{texts.noText}</p>}
      <Blocks app={app} article={article} blocks={blocks} open={(at) => state.openQuotes.has(at)} toggle={(at) => app.toggleQuote(at)} />
      {notes.signed && <p class="article-note quiet">{texts.noteSigned}</p>}
      {notes.cut && <p class="article-note quiet">{texts.noteCut}</p>}
    </div>
  );
}

interface BlocksProps {
  app: App;
  article: Article;
  blocks: readonly Block[];
  open: (at: number) => boolean;
  toggle: (at: number) => void;
}

function Blocks({ app, article, blocks, open, toggle }: BlocksProps) {
  return (
    <>
      {blocks.map((block, at) => {
        switch (block.kind) {
          case "text":
            return <Text key={at} class="article-text" pieces={block.pieces} />;
          case "signature":
            return <section key={at} class="article-signature" aria-label={texts.signature}><Text class="article-text" pieces={block.pieces} /></section>;
          case "quote":
            return (
              <div key={at} class="article-quotes">
                {block.long && (
                  <button class="button article-fold" aria-expanded={open(at)} onClick={() => toggle(at)}>
                    <span aria-hidden="true">{open(at) ? "▾ " : "▸ "}</span>{texts.quotedLines(block.lines)}
                  </button>
                )}
                {(!block.long || open(at)) && block.quotes.map((quote, place) => (
                  <blockquote key={place} class={classes("article-quote", levels[Math.min(quote.level, levels.length) - 1])}>
                    <Text class="article-text" pieces={quote.pieces} />
                  </blockquote>
                ))}
              </div>
            );
          case "attachment":
            return <Attachment key={at} app={app} block={block} />;
          case "article":
            return <Inner key={at} app={app} article={article} block={block} />;
        }
      })}
    </>
  );
}

const levels = ["is-level-1", "is-level-2", "is-level-3"];

function Inner({ app, article, block }: { app: App; article: Article; block: Extract<Block, { kind: "article" }> }) {
  const [open, setOpen] = useState<ReadonlySet<number>>(new Set());
  return (
    <section class="article-inner" aria-label={texts.forwarded}>
      <h3 class="article-inner-title"><bdi>{block.subject || texts.forwarded}</bdi></h3>
      <p class="article-by quiet"><bdi class="article-author">{block.from}</bdi> <bdi class="article-date">{fullDate(block.date) || block.date}</bdi></p>
      <Blocks app={app} article={article} blocks={block.blocks} open={(at) => open.has(at)} toggle={(at) => {
        const next = new Set(open);
        if (!next.delete(at)) {
          next.add(at);
        }
        setOpen(next);
      }} />
    </section>
  );
}

/** Text from strangers. Each line has its own direction of writing (plaintext), and cannot turn what is around it. */
function Text({ class: name, pieces }: { class: string; pieces: readonly Piece[] }) {
  return (
    <div class={name}>
      {pieces.map((piece, at) => (typeof piece === "string" ? piece : (
        <span key={at}>
          <a class="article-link" href={piece.href} title={piece.href} target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer"><bdi>{piece.text}</bdi></a>
          {piece.host && <span class="article-link-host"> ({texts.linkGoesTo(piece.host)})</span>}
        </span>
      )))}
    </div>
  );
}

// gonn asks for at most four requests for attachments at once.
const imageSlots = new Slots(4);

function Attachment({ app, block }: { app: App; block: Extract<Block, { kind: "attachment" }> }) {
  const [wanted, setWanted] = useState(false);
  const place = app.placeOfShown();
  const name = block.name || texts.attachmentWithoutName;
  if (!place) {
    return null;
  }
  return (
    <section class="attachment" aria-label={texts.attachment}>
      <p class="attachment-line">
        <bdi class="attachment-name">{name}</bdi>
        <span class="attachment-type quiet"><bdi>{block.type}</bdi>, {sizeText(block.size)}</span>
        {block.image && !wanted && <button class="button is-framed" aria-label={texts.showImageName(name)} onClick={() => setWanted(true)}>{texts.showImage}</button>}
        <a class="button is-framed" aria-label={texts.saveName(name)} href={partPath(place.group, place.number, block.number)} download>{texts.save}</a>
      </p>
      {wanted && <Picture app={app} src={partPath(place.group, place.number, block.number, true)} name={name} />}
    </section>
  );
}

/** Loads when a slot is free, and tries again a little later if gonn was busy. */
function Picture({ app, src, name }: { app: App; src: string; name: string }) {
  const [attempt, setAttempt] = useState(0);
  const [ready, setReady] = useState(false);
  const give = useRef<(() => void) | undefined>(undefined);
  useLayoutEffect(() => {
    let here = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const take = () => void imageSlots.take().then((back) => {
      if (here) {
        give.current = back;
        setReady(true);
      } else {
        back();
      }
    });
    if (attempt === 0) {
      take();
    } else if (attempt < 4) {
      timer = setTimeout(take, attempt * 1500);
    }
    return () => {
      here = false;
      clearTimeout(timer);
      give.current?.();
    };
  }, [attempt]);
  if (attempt >= 4) {
    return <p class="article-note" role="status">{texts.imageFailed}</p>;
  }
  if (!ready) {
    return <p class="article-note quiet">{texts.starting}</p>;
  }
  return (
    <img class="attachment-image" src={src} alt={name}
      onLoad={() => {
        give.current?.();
        app.scrolled();
      }}
      onError={() => {
        setReady(false);
        setAttempt(attempt + 1);
      }}
    />
  );
}
