import type { Group } from "../logic/api";
import type { App } from "../logic/app";
import { texts } from "../logic/texts";

export function GroupsView({ app, groups }: { app: App; groups: readonly Group[] }) {
  return (
    <ul id="groups" class="groups" aria-label={texts.groups}>
      {groups.map((group) => (
        <li key={group.name} class="group">
          <button class="button" onClick={() => app.go({ screen: "group", group: group.name })}>{group.name}</button>
        </li>
      ))}
    </ul>
  );
}
