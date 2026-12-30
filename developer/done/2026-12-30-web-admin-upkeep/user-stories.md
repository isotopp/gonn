# Web admin, stage 4: settings and upkeep

Status: approved in advance by the operator on 2026-12-30.

## Problem statement

After stages 1 to 3, the browser covers what comes up every week. What comes up now and then still needs the commands, and that is where one looks up the syntax each time: a setting, a new buffer, the key of a hierarchy, the moderators list, a check of the stores.

This epic adds these to the [web admin interface](../2026-12-30-web-admin/user-stories.md). The [plan](../2026-12-30-web-admin/plan.md) has what holds for all stages, and [ADR 0003](../2026-12-30-web-admin/adr/0003-what-only-the-commands-can-do.md) what stays with the commands.

## Out of scope

- What ADR 0003 leaves to the commands: admin accounts, settings that name files or programs, and the mail server with its login.
- Settings that need a restart are shown and not changed. Restarting gonn from the browser is out too.
- An editor for the raw files.
- Backup and restore, and new certificates.

## US-01: See and change settings

As an operator, I want to change a setting without looking up its name.

- All settings are there by section, with value, default, source, a line that explains each, and a link to the reference. A search finds them by name and words.
- Those that take effect at once can be changed, with a field that fits: a switch, a number, a duration, a size. gonn checks the value, and its reason for a no is shown at the field.
- A value that a flag or variable sets says so, since a change in the file would do nothing now.
- The others are shown with the reason and the command or file that changes them.
- **Before a change that could cut people off**, such as switching off a listener or moving it, the page says who loses access. That includes you, if it is the web port or `web.admin`: then it names the command that undoes it.
- "Reload" reads the files again, and shows what gonn says to it.

Evidence: a setting of each kind; each setting of ADR 0003, which is refused by the interface also if one asks it directly.

## US-02: Moderators and the message of the day

As an operator, I want to edit both texts where I see what they do.

- The moderators list can be edited as a whole. An error is shown at its line. For a group, the page says which address it gives, for the list as it is and as edited.
- The message of the day can be edited, with a preview as readers see it, and removed.
- A test of the mail server says at which step it fails, as `gonn mail check` does.

Evidence: a list with an error in the middle; a change by hand in between; a mail server that refuses the login.

## US-03: Keys of control messages

As an operator, I want to see whom I trust to change my groups.

- The list has each key with owner, groups, state, age and strength, and says what a good signature with it does.
- Switch a key on or off, change its groups, remove it, install the default keys, and import one from a file or pasted text. gonn shows what is in it before it is taken.
- For a changed pattern, the page says which carried groups it covers.

Evidence: an import, up to a signed message that takes effect; a file with a secret key and one with two keys, which are refused.

## US-04: Storage

As an operator, I want to see how long articles stay, and to add space or change rules safely.

- The page has the metabufs with their buffers, sizes, state and articles, how long each keeps articles at the present rate, and the rules in their order. For a group, it says which rule takes it.
- Changes are staged, as with the commands, and shown beside the present state. "Apply" says what will happen and how much space it takes. The staged changes can be dropped.
- Retire, drain and remove a buffer, with what is lost in articles. Draining and removing want the name typed.
- Applying and draining run in the background with their progress.

Evidence: a new metabuf with a rule, applied, and an article that lands there; a drain; too little space.

## US-05: Maintenance jobs

As an operator, I want to run the occasional job and see how it ended.

- Expiry, the check of the stores, and making the header file again can be started here. Each says before what it does, how long it may take, and what happens if it finds something. The check of the stores says that damage stops admission.
- The state of the header file and the last runs with their results are on the page.

Evidence: each job from its start to its result; a second start while one runs.

## US-06: The documentation says it

- The chapters on configuration, storage, groups, readers and maintenance show the way in the browser beside the command, briefly.
- A table in the chapter on the web admin interface says for each command whether the browser has it, and if not, why. A test compares it with the commands.

## Definition of done

- The criteria hold with the evidence named. `make check` and `make web-test` pass on the merged result. The epic adds at most 4 seconds to `make check`.
- A review of the whole web admin interface against ADR 0003 is in `security-review.md`, with its findings resolved.
- `demo.md` changes a setting, imports a key, adds a buffer and runs a check. `CHANGELOG.md` has the entry.

## Notes

- **The least urgent of the four stages.** It can wait until some weeks of use show which of these are missed. Its stories do not need each other.
- "How long each keeps articles" is an estimate from the rate of the last day, and says so.
