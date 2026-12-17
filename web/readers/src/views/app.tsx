import type { App, State } from "../logic/app";
import { texts } from "../logic/texts";
import { keyText } from "../logic/commands";
import { endOfThread, readingPlace } from "../logic/reading";
import { chosenThreads, isLastPage, pageNumber } from "../logic/visit";
import { ArticleView } from "./article";
import { AllGroupsView, GroupsView } from "./groups";
import { DialogView } from "./dialogs";
import { LoginView } from "./login";
import { MenuView } from "./menu";
import { useApp } from "./use";

export function AppView({ app }: { app: App }) {
  const state = useApp(app);
  if (state.phase === "login") {
    return <LoginView app={app} login={state.login} />;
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
      <header id="header" class="app-header">
        <button class="button" onClick={() => app.go({ screen: "groups" })}>{texts.groups}</button>
        <h1 id="title" class="app-title">{title(state)}</h1>
        <span id="place" class="app-place quiet">{placeText(app)}</span>
        <button class="button" aria-haspopup="dialog" onClick={() => app.run("settings")}>{texts.settings}</button>
        <button class="button" aria-haspopup="dialog" onClick={() => app.run("help")}>{texts.keys}<kbd class="key">?</kbd></button>
        <button class="button logout" onClick={() => void app.logout()}>{texts.logout}</button>
      </header>
      <main id="main" class="app-main" onScroll={() => app.scrolled()}>
        {state.motd && state.place.screen !== "group" && <MotdView text={state.motd} onClose={() => app.closeMotd()} />}
        {state.place.screen === "groups" && <GroupsView app={app} state={state} />}
        {state.place.screen === "all" && <AllGroupsView app={app} state={state} />}
        {state.place.screen === "group" && <GroupView app={app} state={state} group={state.place.group} />}
      </main>
      <footer id="footer" class="app-footer">
        {state.visit && state.visit.starts.length > 1 && app.screen === "menu" && (
          <button class="button" onClick={() => app.run("previousPage")}>{texts.previousPage}</button>
        )}
        <span class="grow" />
        {app.screen === "article" && <button class="button" onClick={() => app.run("back")}>{app.backText}</button>}
        {app.screen === "article" && state.peeks.length === 0 && state.visit?.reading && endOfThread(state.visit) > state.visit.reading.at + 1 && (
          <button class="button" onClick={() => app.run("skipThread")}>{texts.skipThread}<kbd class="key">k</kbd></button>
        )}
        {app.screen === "menu" && state.visit && state.visit.chosen.size > 0 && !isLastPage(state.visit) && (
          <button class="button" onClick={() => app.run("readNow")}>{texts.readNow}<kbd class="key">{keyText("Z")}</kbd></button>
        )}
        <button id="go" class="button is-main go" onClick={() => app.goOn()}>
          {app.goText}
          {state.place.screen !== "all" && <kbd class="key">Space</kbd>}
        </button>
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

function title({ place }: State): string {
  switch (place.screen) {
    case "groups":
      return texts.myGroups;
    case "all":
      return texts.findGroups;
    case "group":
      return place.group;
  }
}

function placeText(app: App): string {
  const { state } = app;
  const { groups, visit, opening } = state;
  switch (app.screen) {
    case "all":
      return "";
    case "groups":
      return groups ? texts.groupsWithNews(groups.groups.filter((group) => group.unread > 0).length) : "";
    case "article": {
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
      const { hidden, olderUnread } = visit.menu;
      return [
        opening && texts.openLabel,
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
  return (
    <div class="start">
      <p class="start-text" role="status">{state.menuProblem || texts.loadingGroup(group)}</p>
      {state.menuProblem && <button class="button is-framed" onClick={() => void app.loadMenu(group)}>{texts.tryAgain}</button>}
    </div>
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
