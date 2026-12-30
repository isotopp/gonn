import type { ComponentChildren } from "preact";
import { useEffect, useRef } from "preact/hooks";

export interface LoginProps {
  readonly title: string;
  readonly intro: string;
  /** The labels of the two fields. */
  readonly username: string;
  readonly password: string;
  /** What the button says while gonn checks the password. */
  readonly busyText: string;
  readonly login: { readonly busy: boolean; readonly error: string; readonly username: string };
  /** The note that Caps Lock is on. */
  readonly caps?: string | false;
  /** Shown above the fields. */
  readonly children?: ComponentChildren;
  onLogin(username: string, password: string): void;
}

export function LoginForm({ title, intro, username: nameLabel, password: passwordLabel, busyText, login, caps, children, onLogin }: LoginProps) {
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
    onLogin(username.current!.value, secret);
  };

  return (
    <main class="app-main" aria-labelledby="login-title">
      <section id="login" class="login" aria-labelledby="login-title">
        <h1 id="login-title" class="login-title">{title}</h1>
        <p class="login-intro quiet">{intro}</p>
        {children}
        <form class="login-form" onSubmit={submit}>
          <label class="login-label" for="username">{nameLabel}</label>
          <input ref={username} id="username" name="username" class="field" required defaultValue={login.username}
            autocomplete="username" autocapitalize="none" spellcheck={false} />
          <label class="login-label" for="password">{passwordLabel}</label>
          <input ref={password} id="password" name="password" class="field" type="password" required
            autocomplete="current-password" aria-describedby="login-error" />
          <p class="caps" role="status">{caps}</p>
          <button class="button is-main login-button" type="submit" disabled={login.busy}>
            {login.busy ? busyText : title}
          </button>
          <p id="login-error" class="login-error error" role="alert">{login.error}</p>
        </form>
      </section>
    </main>
  );
}
