import { useEffect } from "preact/hooks";
import type { App, State } from "../logic/app";
import { placeText as placeInSearch } from "../logic/search";
import { texts } from "../logic/texts";
import { endOfThread, readingPlace } from "../logic/reading";
import { chosenThreads, hiddenThreads, isLastPage, pageNumber } from "../logic/visit";
import { ArticleView } from "./article";
import { AskingView, CatchUpView } from "./catchup";
import { CommandButton } from "./command";
import { AllGroupsView, GroupsView } from "./groups";
import { DialogView } from "./dialogs";
import { LaterView } from "./later";
import { LoginView } from "./login";
import { MenuView } from "./menu";
import { RulesView } from "./rules";
import { SearchView, ThreadView } from "./search";
import { useApp } from "../../../shared/views/use";
import { DraftView, WriteView } from "./write";

export function AppView({ app }: { app: App }) {
  const state = useApp(app);
  const name = texts.documentTitle(state.phase === "in" ? title(app) : texts.appName);
  useEffect(() => {
    document.title = name;
  }, [name]);
  if (state.phase === "login") {
    return <LoginView app={app} state={state} />;
  }
  if (state.phase === "starting") {
    return (
      <main class="app-main start">
        <p class="start-text" role="status">{state.problem || texts.starting}</p>
        {state.problem && <button class="button is-framed" onClick={() => void app.start()}>{texts.tryAgain}</button>}
      </main>
    );
  }
  return (
    <>
      <header id="header" class="app-header" aria-label={texts.headerName}>
        <button class="button" onClick={() => app.go({ screen: "groups" })}>{texts.groups}</button>
        <h1 id="title" class="app-title">{title(app)}</h1>
        <span id="caps" class="caps" role="status">{state.caps && app.singleKeys && texts.capsLock}</span>
        <span id="place" class="app-place quiet">{placeText(app)}</span>
        {!state.narrow && <CommandButton app={app} id="search" class="button">{texts.searchAllGroups}</CommandButton>}
        {/* A narrow window has no room for them, and shows them under "More". */}
        {!state.narrow && <CommandButton app={app} id="settings" class="button" popup="dialog">{texts.settings}</CommandButton>}
        <CommandButton app={app} id="help" class="button" popup="dialog">{texts.more}</CommandButton>
        {!state.narrow && <CommandButton app={app} id="logout" class="button logout">{texts.logout}</CommandButton>}
      </header>
      <div id="connection" class="connection" role="status">
        {(state.offline || app.marksWait) && (
          <p class="connection-text">
            {state.offline ? texts.noConnection : texts.marksWait}
            <button class="button is-framed" onClick={() => app.tryAgain()}>{texts.tryAgain}</button>
          </p>
        )}
      </div>
      {app.hasDraft && app.screen !== "write" && <DraftView app={app} />}
      {app.intro !== undefined && <IntroView app={app} step={app.intro} />}
      <main id="main" class="app-main" aria-labelledby="title" onScroll={() => app.scrolled()}>
        {app.screen === "write" ? <WriteView app={app} writing={state.writing!} /> : <ScreenView app={app} state={state} />}
      </main>
      <footer id="footer" class="app-footer" aria-label={texts.footerName}>
        {state.visit && state.visit.starts.length > 1 && app.screen === "menu" && (
          <CommandButton app={app} id="previousPage" class="button" label={texts.previousPage}>{state.narrow ? texts.previousPageShort : texts.previousPage}</CommandButton>
        )}
        {state.visit && app.screen === "menu" && !state.narrow && !state.visit.found && <CommandButton app={app} id="find" class="button">{texts.find}</CommandButton>}
        {state.visit && app.screen === "menu" && !state.narrow && (state.visit.showHidden || hiddenThreads(state.visit) > 0) && (
          <CommandButton app={app} id="hiddenThreads" class="button">{state.visit.showHidden ? texts.leaveOutHidden : texts.showHidden(hiddenThreads(state.visit))}</CommandButton>
        )}
        {app.screen === "menu" && state.visit && !state.narrow && <CommandButton app={app} id="rules" class="button">{texts.rulesList}</CommandButton>}
        {app.screen === "menu" && state.visit && app.mayPost && !state.narrow && <CommandButton app={app} id="newThread" class="button">{texts.newThread}</CommandButton>}
        {app.screen === "write" && <CommandButton app={app} id="closeWriting" class="button" label={texts.keepForNow}>{state.narrow ? texts.keepForNowShort : texts.keepForNow}</CommandButton>}
        {app.screen === "write" && <CommandButton app={app} id="discard" class="button">{texts.discard}</CommandButton>}
        <span class="grow" />
        {app.screen === "thread" && <CommandButton app={app} id="back" class="button" label={texts.backToHits}>{state.narrow ? texts.previousPageShort : texts.backToHits}</CommandButton>}
        {app.screen === "article" && <CommandButton app={app} id="back" class="button" label={app.backText}>{state.narrow ? (app.backText === texts.backToMenu ? texts.backToMenuShort : texts.previousPageShort) : app.backText}</CommandButton>}
        {app.screen === "article" && !state.narrow && <CommandButton app={app} id="later" class="button">{texts.keep}</CommandButton>}
        {app.screen === "article" && state.peeks.length === 0 && state.visit?.reading && endOfThread(state.visit) > state.visit.reading.at + 1 && (
          <CommandButton app={app} id="skipThread" class="button" label={texts.skipThread}>{state.narrow ? texts.skipThreadShort : texts.skipThread}</CommandButton>
        )}
        {app.screen === "menu" && state.visit && state.visit.chosen.size > 0 && !state.narrow && !isLastPage(state.visit) && (
          <CommandButton app={app} id="readNow" class="button">{texts.readNow}</CommandButton>
        )}
        <CommandButton app={app} id="go" elementId="go" class="button is-main go"><span class="go-text">{app.goText}</span></CommandButton>
      </footer>
      <DialogView app={app} state={state} />
      {/* Both stay in the page, so that a screen reader hears each change. */}
      <div id="message" class="message" role="status">
        {state.message && (
          <p key={state.message.id} class="message-box">
            <span class="message-text">{state.message.text}</span>
            {state.message.undo && <button class="message-undo" onClick={() => app.undo()}>{texts.undo}</button>}
          </p>
        )}
      </div>
      <div id="announcer" class="spoken" aria-live="polite">
        {state.announcement && <p key={state.announcement.id}>{state.announcement.text}</p>}
      </div>
    </>
  );
}

function ScreenView({ app, state }: { app: App; state: State }) {
  return (
    <>
      {app.motd && <MotdView text={app.motd} onClose={() => app.closeMotd()} />}
      {state.place.screen === "groups" && <GroupsView app={app} state={state} />}
      {state.place.screen === "all" && <AllGroupsView app={app} state={state} />}
      {state.place.screen === "catchUp" && <CatchUpView app={app} state={state} />}
      {state.place.screen === "rules" && <RulesView app={app} state={state} />}
      {state.place.screen === "later" && (app.shown ? <ArticleView app={app} state={state} shown={app.shown} /> : <LaterView app={app} state={state} />)}
      {state.place.screen === "search" && (app.shown ? <ArticleView app={app} state={state} shown={app.shown} /> : state.place.thread ? <ThreadView app={app} state={state} place={state.place} /> : <SearchView app={app} state={state} />)}
      {state.place.screen === "group" && <GroupView app={app} state={state} group={state.place.group} />}
    </>
  );
}

function title({ state: { place, writing } }: App): string {
  if (writing?.open) {
    return writing.answers === undefined ? texts.newThread : texts.answerTitle;
  }
  switch (place.screen) {
    case "groups":
      return texts.myGroups;
    case "all":
      return texts.findGroups;
    case "later":
      return texts.laterTitle;
    case "rules":
      return texts.rulesTitle;
    case "catchUp":
      return texts.catchUpTitle;
    case "group":
      return place.group;
    case "search":
      // An article is called by its group, since each can be from another one. The words stay out of the browser's history.
      return place.open ? place.open.group : place.thread ? texts.wholeThreadTitle : texts.searchAllGroups;
  }
}

function placeText(app: App): string {
  const { state } = app;
  const { groups, visit, awaiting, later } = state;
  switch (app.screen) {
    case "all":
    case "catchUp":
    case "write":
      return "";
    case "groups":
      return groups ? texts.groupsWithNews(groups.groups.filter((group) => group.unread > 0).length) : "";
    case "rules":
      return state.rules ? texts.rulesCount(state.rules.length) : "";
    case "later":
      return later ? texts.articles(later.articles.length) : "";
    case "search":
    case "thread":
      return placeInSearch(app);
    case "article": {
      if (state.peeks.length === 0 && state.place.screen === "later") {
        return texts.laterPlace(later!.at! + 1, later!.articles.length);
      }
      if (state.peeks.length === 0 && state.place.screen === "search") {
        return placeInSearch(app);
      }
      if (state.peeks.length > 0 || !visit?.reading) {
        return texts.preview;
      }
      const { thread, threads, article, articles } = readingPlace(visit);
      return texts.readingPlace(thread, threads, article, articles);
    }
    case "menu": {
      if (!visit) {
        return "";
      }
      const { page, pages } = pageNumber(visit);
      const threads = chosenThreads(visit);
      const { olderUnread } = visit.menu;
      const hidden = hiddenThreads(visit);
      return [
        awaiting && { open: texts.openLabel, later: texts.keepLabel }[awaiting],
        hidden > 0 && texts.hidden(hidden),
        olderUnread > 0 && texts.olderUnread(olderUnread),
        threads > 0 && texts.threadsSelected(threads),
        texts.page(page, pages),
      ].filter(Boolean).join(" · ");
    }
  }
}

function GroupView({ app, state, group }: { app: App; state: State; group: string }) {
  if (app.shown) {
    return <ArticleView app={app} state={state} shown={app.shown} />;
  }
  if (state.visit) {
    return <MenuView app={app} visit={state.visit} />;
  }
  if (state.asking) {
    return <AskingView app={app} asking={state.asking} />;
  }
  return (
    <div class="start">
      <p class="start-text" role="status">{state.menuProblem || texts.loadingGroup(group)}</p>
      {state.menuProblem && <button class="button is-framed" onClick={() => void app.loadMenu(group)}>{texts.tryAgain}</button>}
    </div>
  );
}

/** It leaves the focus where it is. A screen reader hears each step. */
function IntroView({ app, step }: { app: App; step: 0 | 1 | 2 }) {
  return (
    <section id="intro" class="notice intro" aria-labelledby="intro-title">
      <div class="notice-text" role="status">
        <h2 id="intro-title" class="notice-title">{texts.introOf(step)}</h2>
        <p key={step} class="intro-text">{texts.introText(step, app.singleKeys && !app.state.narrow)}</p>
      </div>
      <div class="intro-actions">
        <button class="button is-framed" onClick={() => app.nextStep()}>{step === 2 ? texts.introDone : texts.introNext}</button>
        {step < 2 && <button class="button" onClick={() => app.skipIntro()}>{texts.introSkip}</button>}
      </div>
    </section>
  );
}

function MotdView({ text, onClose }: { text: string; onClose: () => void }) {
  return (
    <section id="motd" class="notice motd" aria-labelledby="motd-title">
      <div class="notice-text">
        <h2 id="motd-title" class="notice-title">{texts.motd}</h2>
        <bdi class="motd-text">{text}</bdi>
      </div>
      <button class="button is-framed" onClick={onClose}>{texts.close}</button>
    </section>
  );
}
