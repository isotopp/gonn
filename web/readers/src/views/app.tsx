import type { App } from "../logic/app";
import { texts } from "../logic/texts";
import { GroupsView } from "./groups";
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
        <h1 id="title" class="app-title">{state.place.screen === "group" ? state.place.group : texts.appName}</h1>
        <button class="button logout" onClick={() => void app.logout()}>{texts.logout}</button>
      </header>
      <main id="main" class="app-main">
        {state.problem && <p class="notice error" role="alert">{state.problem}</p>}
        {state.motd && <MotdView text={state.motd} onClose={() => app.closeMotd()} />}
        {state.place.screen !== "group" && <GroupsView app={app} groups={state.groups?.groups ?? []} />}
      </main>
    </>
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
