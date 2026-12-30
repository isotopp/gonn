import { LoginForm } from "../../../shared/views/login";
import type { App, State } from "../logic/app";
import { texts } from "../logic/texts";

export function LoginView({ app, state }: { app: App; state: State }) {
  return (
    <LoginForm title={texts.login} intro={state.login.again ? texts.loginAgain : texts.loginIntro}
      username={texts.username} password={texts.password} busyText={texts.loginBusy}
      login={state.login} caps={state.caps && texts.capsLock} onLogin={(username, password) => void app.login(username, password)} />
  );
}
