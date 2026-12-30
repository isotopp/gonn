import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";
import { ApiError } from "../logic/api";
import type { App } from "../logic/app";
import type { Edit } from "../logic/edit";
import { groupPath, moderationBody, moderationOf, type GroupState, type GroupUses, type Moderation } from "../logic/groups";
import type { PageProps } from "../logic/pages";
import { addressOf } from "../logic/place";
import { trash, type StorageAnswer } from "../logic/storage";
import { Confirm } from "../views/confirm";
import { EditNotes, SaveButton, useEdit } from "../views/edit";
import { Field } from "../views/field";
import { KeepsText } from "../views/keeps";
import { PageLink } from "../views/link";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";

export const groupFields = { name: "Name", moderated: "Moderated", submission: "Mail to the moderator", description: "Description" };

export function Group({ app, params }: PageProps) {
  const name = params.group!;
  const path = groupPath(name);
  const edit = useEdit<GroupState>(app, path);
  const uses = useLoaded<GroupUses>(app, `${path}/uses`);
  const [asked, setAsked] = useState(false);
  /** The form that was saved last, as long as nothing else is typed. */
  const [saved, setSaved] = useState("");
  const { data, loadError, stale } = edit.state;
  if (loadError instanceof ApiError && loadError.code === "not_found") {
    return <p>This site does not carry <bdi>{name}</bdi>. <a class="link" href={addressOf("/groups")}>All groups</a></p>;
  }
  const gone = stale?.now === null;
  const type = (field: string, value: string) => {
    setSaved("");
    edit.type(field, value);
  };
  const save = async (field: string, body: unknown) => {
    if (gone) {
      return; // What was typed is only there to be copied.
    }
    setSaved("");
    if (await edit.save("POST", `${path}/${field}`, body, [field])) {
      setSaved(field);
      void uses.reload();
    }
  };
  return (
    <>
      <EditNotes edit={edit} names={groupFields} />
      {gone && <p><a class="link" href={addressOf("/groups")}>All groups</a></p>}
      {!data && loadError === undefined && <p class="quiet">Loading…</p>}
      {data && (
        <>
          {!gone && <Problem error={uses.error} onRetry={() => void uses.reload()} />}
          {!gone && uses.data && <Uses app={app} uses={uses.data} />}
          <form class="group-form" aria-label="Description" onSubmit={(event) => {
            event.preventDefault();
            void save("description", { description: edit.value("description", data.description ?? "").trim() });
          }}>
            <DescriptionField value={edit.value("description", data.description ?? "")} onInput={(value) => type("description", value)} />
            {!gone && <Save edit={edit} done={saved === "description"}>Save the description</Save>}
          </form>
          <form class="group-form" aria-label="Moderation" onSubmit={(event) => {
            event.preventDefault();
            void save("moderation", moderationBody(edit.value("moderation", moderationOf(data))));
          }}>
            <ModerationField value={edit.value("moderation", moderationOf(data))} onInput={(value) => type("moderation", value)} />
            {!gone && <Save edit={edit} done={saved === "moderation"}>Save the moderation</Save>}
          </form>
          {!gone && <p class="group-actions"><button class="button is-framed is-danger" onClick={() => setAsked(true)}>Remove the group…</button></p>}
        </>
      )}
      {asked && (
        <Removal app={app} name={name} onConfirm={() => edit.change("DELETE", path)} onClose={(done) => {
          setAsked(false);
          if (done) {
            app.go(addressOf("/groups"));
          }
        }} />
      )}
    </>
  );
}

/** It asks only when it can say what is lost. */
function Removal({ app, name, onConfirm, onClose }: { app: App; name: string; onConfirm: () => Promise<unknown>; onClose: (done: boolean) => void }) {
  const { data, error, reload } = useLoaded<{ text: string }>(app, `${groupPath(name)}/removal`);
  if (!data) {
    return <Problem error={error} onRetry={() => void reload()} />;
  }
  return <Confirm title={`Stop carrying ${name}?`} action="Remove the group" name={name} onConfirm={onConfirm} onClose={onClose}>{data.text}</Confirm>;
}

function Save({ edit, done, children }: { edit: Edit<GroupState>; done: boolean; children: ComponentChildren }) {
  return (
    <p class="group-actions">
      <SaveButton edit={edit}>{children}</SaveButton>
      <span class="quiet" role="status">{done && "Saved."}</span>
    </p>
  );
}

/** How long the metabuf keeps articles. The page does without it if gonn cannot say. */
function Kept({ app, metabuf }: { app: App; metabuf: string }) {
  const { data } = useLoaded<StorageAnswer>(app, "/storage");
  const found = data?.metabufs.find(({ name }) => name === metabuf);
  return found ? <span class="group-kept">Keeps articles: <KeepsText keeps={found.keeps} /></span> : null;
}

function Uses({ app, uses: { storage, moderator, peers } }: { app: App; uses: GroupUses }) {
  return (
    <dl class="facts group-uses">
      <Fact name="Articles">
        {storage.to === "trash" ? <>Not stored: rule <bdi>{storage.rule}</bdi> sends them to trash</> : <>In metabuf <bdi>{storage.to}</bdi>, by rule <bdi>{storage.rule}</bdi></>}
        {storage.to !== trash && <Kept app={app} metabuf={storage.to} />}
        <span class="group-note quiet">A crosspost goes by the first rule that takes one of its groups.</span>
      </Fact>
      {moderator && (
        <Fact name="Moderator address">
          {moderator.address ? <bdi>{moderator.address}</bdi> : "None"}
          {moderator.problem && <span class="group-note error"><bdi>{moderator.problem}</bdi></span>}
        </Fact>
      )}
      <Fact name="Peers that get it">
        {peers.length === 0 ? "None" : (
          <ul class="group-peers">
            {peers.map((peer) => <li key={peer.name}><PageLink to="/peers/:peer" params={{ peer: peer.name }}>{peer.name}</PageLink>{peer.paused && ", paused"}</li>)}
          </ul>
        )}
      </Fact>
    </dl>
  );
}

function Fact({ name, children }: { name: string; children: ComponentChildren }) {
  return (
    <div class="fact">
      <dt class="fact-name">{name}</dt>
      <dd class="fact-value">{children}</dd>
    </div>
  );
}

export function DescriptionField({ value, onInput }: { value: string; onInput: (value: string) => void }) {
  // gonn passes on bytes that are not UTF-8, but JSON cannot have them.
  const hint = value.includes("\uFFFD") ? "Each � stands for bytes that are not UTF-8. Saving replaces them." : "One line, for newsreaders. It may be empty.";
  return (
    <Field label="Description" hint={hint}>
      {(input) => <input {...input} autocomplete="off" value={value} onInput={(event) => onInput(event.currentTarget.value)} />}
    </Field>
  );
}

export function ModerationField({ value, onInput }: { value: Moderation; onInput: (value: Moderation) => void }) {
  return (
    <Field label="Moderation" hint="Readers' posts to a moderated group go to its moderator by mail. Wrapped keeps each byte of a post. Plain is for moderators whose software cannot read that.">
      {(input) => (
        <select {...input} value={value} onChange={(event) => onInput(event.currentTarget.value as Moderation)}>
          <option value="unmoderated">Unmoderated</option>
          <option value="wrapped">Moderated, wrapped mail</option>
          <option value="plain">Moderated, plain mail</option>
        </select>
      )}
    </Field>
  );
}
