import { render } from "preact";
import { createApi } from "./logic/api";
import { App } from "./logic/app";
import { AppView } from "./views/app";

const app = new App({
  api: createApi(),
  address: {
    read: () => location.hash,
    write: (hash) => history.pushState(null, "", hash),
  },
});

window.addEventListener("popstate", () => app.addressChanged());
render(<AppView app={app} />, document.getElementById("app")!);
void app.start();
