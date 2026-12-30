import { render } from "preact";
import { buildOf, createApi } from "./logic/api";
import { App } from "./logic/app";
import { pages } from "./pages";
import { AppView } from "./views/app";
import { releaseFocus } from "../../shared/views/leave";
// In this order: each comes before those that build on it.
import "../../shared/styles/theme.css";
import "../../shared/styles/controls.css";
import "../../shared/charts/colours.css";
import "../../shared/charts/colours-dark.css";
import "../../shared/charts/chart.css";
import "./styles/app.css";

const script = document.querySelector<HTMLScriptElement>("script[type=module][src]");
const app = new App({
  api: createApi(buildOf(script?.src ?? "")),
  address: {
    read: () => location.hash,
    write: (hash) => history.pushState(null, "", hash),
    replace: (hash) => {
      try {
        history.replaceState(null, "", hash);
      } catch {
        // Too many changes in a short time: the address keeps an earlier one.
      }
    },
  },
  reload: () => location.reload(),
});

window.addEventListener("popstate", () => app.addressChanged());
document.addEventListener("visibilitychange", () => app.setVisible(!document.hidden));
// Another window may have been in front while this one was visible, with another login.
window.addEventListener("focus", () => app.setVisible(!document.hidden));
window.addEventListener("online", () => void app.check());

releaseFocus();
render(<AppView app={app} pages={pages} host={location.host} />, document.getElementById("app")!);
app.setVisible(!document.hidden);
void app.start();
