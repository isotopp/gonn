import type { App, State } from "../logic/app";
import { texts } from "../logic/texts";
import { AllGroupsView, GroupsView } from "./groups";
import { LoginView } from "./login";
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
        {state.place.screen === "groups" && state.groups && (
          <span id="place" class="app-place quiet">{texts.groupsWithNews(state.groups.groups.filter((group) => group.unread > 0).length)}</span>
        )}
        <button class="button logout" onClick={() => void app.logout()}>{texts.logout}</button>
      </header>
      <main id="main" class="app-main">
        {state.problem && <p class="notice error" role="alert">{state.problem}</p>}
        {state.motd && <MotdView text={state.motd} onClose={() => app.closeMotd()} />}
        {state.place.screen === "groups" && <GroupsView app={app} state={state} />}
        {state.place.screen === "all" && <AllGroupsView app={app} state={state} />}
      </main>
      <footer id="footer" class="app-footer">
        <span class="grow" />
        {state.place.screen !== "group" && (
          <button id="go" class="button is-main go" onClick={() => app.goOn()}>
            {app.step}
            {state.place.screen !== "all" && <kbd class="key">Space</kbd>}
          </button>
        )}
      </footer>
      {/* Both stay in the page, so that a screen reader hears each change. */}
      <div id="message" class="message" role="status">
        {state.message && <p key={state.message.id} class="message-box">{state.message.text}</p>}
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
