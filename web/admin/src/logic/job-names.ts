// The words for the actions that run as jobs. An action that is not here is shown by its
// name.

export const jobNames: Readonly<Record<string, string>> = {
  "group.junk.enable": "Make the group junk",
  "mail.check": "Check the mail server",
  "operator.expire": "Expire old articles",
  "search.rebuild": "Make the header file again",
  "storage.buffer.cleanup": "Remove empty retired buffers",
  "storage.buffer.drain": "Drain a buffer",
  "storage.buffer.remove": "Remove a buffer",
  "storage.check": "Check the stores",
  "storage.sync": "Apply the storage changes",
};

/** What a job does, such as "Drain a buffer: b1". It has names from gonn, so it must be shown as text. */
export function jobTitle({ kind, about }: { readonly kind: string; readonly about: readonly string[] }): string {
  const name = Object.hasOwn(jobNames, kind) ? jobNames[kind]! : kind;
  return about.length > 0 ? `${name}: ${about.join(", ")}` : name;
}
