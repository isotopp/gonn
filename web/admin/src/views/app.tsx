import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { LoginForm } from "../../../shared/views/login";
import { useApp } from "../../../shared/views/use";
import type { Session } from "../logic/api";
import type { App, State } from "../logic/app";
import { findPage, handbookOf, mayOpen, menuOf, type Page } from "../logic/pages";
import { hashOf } from "../logic/place";
import { clock } from "../logic/time";
import { JobsBar } from "./jobs";
import { Pages } from "./link";
import { Problem } from "./problem";

/** `host` is where the browser found gonn. Before the login, nothing else tells the sites apart. */
export function AppView({ app, pages, host }: { app: App; pages: readonly Page[]; host: string }) {
  const state = useApp(app);
  const name = state.phase === "in" ? `${titleOf(pages, state)} · ${state.site?.name ?? host}` : `Administration · ${host}`;
  useEffect(() => {
    document.title = `${name} · gonn`;
  }, [name]);
  return (
    <>
      {/* It stays in the page, so that a screen reader hears each change. */}
      <div id="connection" class="connection" role="status">
        {state.lost !== undefined && state.phase !== "reload" && (
          <p class="connection-text">
            gonn has not answered since {clock(state.lost, Date.now())}.
            <button class="button is-framed" onClick={() => void app.check()}>Try now</button>
          </p>
        )}
      </div>
      {state.phase === "starting" && <Starting app={app} state={state} />}
      {state.phase === "login" && <Login app={app} state={state} host={host} />}
      {state.phase === "reload" && <OldBuild app={app} />}
      {state.phase === "in" && <Inside app={app} pages={pages} state={state} host={host} />}
    </>
  );
}

function titleOf(pages: readonly Page[], { place }: State): string {
  return findPage(pages, place.path)?.title ?? "No such page";
}

function Starting({ app, state }: { app: App; state: State }) {
  return (
    <main class="app-main start">
      <p class="start-text" role="status">{state.problem || (state.lost === undefined ? "Loading…" : "The page opens as soon as gonn answers.")}</p>
      {state.problem && <button class="button is-framed" onClick={() => void app.start()}>Try again</button>}
    </main>
  );
}

function Login({ app, state, host }: { app: App; state: State; host: string }) {
  const { login } = state;
  return (
    <LoginForm title="Log in" username="Name" password="Password" busyText="Logging in…" login={login}
      intro={login.again ? "Your session has ended. Log in again to go on where you were." : `Administration of the news server at ${host}, for its admin accounts.`}
      onLogin={(username, password) => void app.login(username, password)}>
      {login.noAccounts && <p class="notice notice-text">{login.noAccounts}</p>}
    </LoginForm>
  );
}

function OldBuild({ app }: { app: App }) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current?.focus(), []);
  return (
    <main class="app-main start" aria-labelledby="title">
      <h1 id="title" class="page-title" tabIndex={-1} ref={heading}>gonn has another version now</h1>
      <p class="start-text">This page belongs to the version before and can no longer be used. Load it again to go on at the same place.</p>
      <button class="button is-main" onClick={() => app.reloadPage()}>Load again</button>
    </main>
  );
}

function Inside({ app, pages, state, host }: { app: App; pages: readonly Page[]; state: State; host: string }) {
  // On a phone, the menu is behind a button.
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const session = state.session!;
  const { path } = state.place;
  const menu = menuOf(pages, session.access);
  // The page itself, or the last one on the way to it: /spam/checks is in the menu too, below /spam.
  const nearest = menu.map((page) => page.path).filter((each) => each === path || (each !== "/" && path.startsWith(`${each}/`))).sort((a, b) => b.length - a.length)[0];
  useLayoutEffect(() => setOpen(false), [state.arrivals]);
  const follow = () => {
    if (open) {
      setOpen(false);
      document.getElementById("title")?.focus(); // The link goes with the menu, and to the page that is there already nobody arrives.
    }
  };
  return (
    <>
      <button class="button skip" onClick={() => document.getElementById("title")?.focus()}>Skip to the page</button>
      <header id="header" class="app-header" aria-label="Site and account">
        <button ref={button} class="button is-framed pages-button" aria-expanded={open} aria-controls="pages" onClick={() => setOpen(!open)}>Menu</button>
        <p id="site" class="app-title site"><bdi>{state.site?.name ?? host}</bdi></p>
        <span id="account" class="account quiet"><Account session={session} /></span>
        <button class="button logout" onClick={() => void app.logout()}>Log out</button>
      </header>
      <Problem error={state.logoutError} />
      {session.access === "full" && <JobsBar key={session.name} app={app} />}
      <div class="body">
        <nav id="pages" class={classes("pages", open && "is-open")} aria-label="Pages" onKeyDown={(event) => {
          if (event.key === "Escape" && open) {
            setOpen(false);
            button.current?.focus();
          }
        }}>
          <p class="pages-account quiet">Logged in as <Account session={session} /></p>
          <ul class="pages-list">
            {menu.map((page) => (
              <li key={page.path}>
                <a class="pages-link" href={hashOf({ path: page.path, query: {} })} onClick={follow}
                  aria-current={page.path !== nearest ? undefined : page.path === path ? "page" : "true"}>{page.title}</a>
              </li>
            ))}
          </ul>
        </nav>
        <main id="main" class="app-main" aria-labelledby="title">
          <PageView key={`${session.name} ${path}`} app={app} pages={pages} state={state} />
        </main>
      </div>
    </>
  );
}

function Account({ session }: { session: Session }) {
  return <><bdi>{session.name}</bdi>{session.access === "read-only" && ", read-only"}</>;
}

function PageView({ app, pages, state }: { app: App; pages: readonly Page[]; state: State }) {
  const heading = useRef<HTMLHeadingElement>(null);
  useLayoutEffect(() => {
    // Not when the app starts, since nothing was left then.
    if (state.arrivals > 0) {
      heading.current!.focus();
    }
  }, [state.arrivals]);
  const found = findPage(pages, state.place.path);
  const session = state.session!;
  const allowed = found && mayOpen(found.page, session.access);
  const View = found?.page.view;
  return (
    <div class="page">
      <header class="page-header">
        <h1 id="title" class="page-title" tabIndex={-1} ref={heading}><bdi>{titleOf(pages, state)}</bdi></h1>
        <a class="link" href={handbookOf(found?.page.chapter)} target="_blank" rel="noopener">Handbook<span class="spoken"> (opens a new tab)</span></a>
      </header>
      {!found && <p>There is no page at this address. The menu has all pages that there are for you.</p>}
      {found && !allowed && (
        <>
          <p>This page is for accounts with full access. Yours, <bdi>{session.name}</bdi>, is read-only: it sees the statistics.</p>
          <p class="quiet">Somebody with a shell on the server can change that with <code class="code">gonn admin access</code>.</p>
        </>
      )}
      {found && allowed && View && <Pages.Provider value={pages}><View app={app} pages={pages} params={found.params} query={state.place.query} /></Pages.Provider>}
    </div>
  );
}
