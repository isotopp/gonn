import { useEffect, useRef } from "preact/hooks";
import type { App, State } from "../logic/app";
import { texts } from "../logic/texts";

export function LoginView({ app, state }: { app: App; state: State }) {
  const { login } = state;
  const username = useRef<HTMLInputElement>(null);
  const password = useRef<HTMLInputElement>(null);

  // First the name, and after a failure or an ended session the password.
  useEffect(() => {
    if (!login.busy) {
      (login.username ? password : username).current?.focus();
    }
  }, [login.busy]);

  const submit = (event: Event) => {
    event.preventDefault();
    const secret = password.current!.value;
    password.current!.value = "";
    void app.login(username.current!.value, secret);
  };

  return (
    <main class="app-main" aria-labelledby="login-title">
      <section id="login" class="login" aria-labelledby="login-title">
        <h1 id="login-title" class="login-title">{texts.login}</h1>
        <p class="login-intro quiet">{login.again ? texts.loginAgain : texts.loginIntro}</p>
        <form class="login-form" onSubmit={submit}>
          <label class="login-label" for="username">{texts.username}</label>
          <input ref={username} id="username" name="username" class="field" required defaultValue={login.username}
            autocomplete="username" autocapitalize="none" spellcheck={false} />
          <label class="login-label" for="password">{texts.password}</label>
          <input ref={password} id="password" name="password" class="field" type="password" required
            autocomplete="current-password" aria-describedby="login-error" />
          <p class="caps" role="status">{state.caps && texts.capsLock}</p>
          <button class="button is-main login-button" type="submit" disabled={login.busy}>
            {login.busy ? texts.loginBusy : texts.login}
          </button>
          <p id="login-error" class="login-error error" role="alert">{login.error}</p>
        </form>
      </section>
    </main>
  );
}
