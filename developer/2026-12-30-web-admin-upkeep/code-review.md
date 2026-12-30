# Code review of stage 4

Reviewed on 2026-12-30: all of the epic since its start, up to T-05, by two axes: the standards of the project, and the [stories](user-stories.md) and [tickets](tickets.md). T-07 has the [security review](reports/security-review.md) of the whole admin interface. Each finding was checked against the code before it was mended. All of them were right.

## Bugs

| Finding | What became of it |
|---|---|
| **A failing disk could make gonn unable to start.** If the last step of saving `storage.yaml` failed, the sync of its directory, a `storage sync` deleted the new buffers that the file already named. | Mended. The change counts as done, and gonn says that a power failure may undo it. Eight changes are tested, each with a restart after it. |
| **The file of a removed buffer that could not be deleted** stopped the next start once a new buffer had its name. | Mended. The old file goes before the new buffer is made. |
| **The settings page warned by what it had loaded, not by what is so now.** "Before", the command to undo it and the list of who is connected could be hours old. | Mended. The page asks gonn before each question. |
| **Settings that change together were judged one by one,** so the page promised addresses of services that were going off. | Mended for all of them. |
| **A listener could not move to another address with its port on Linux,** such as from `127.0.0.1:8443` to `0.0.0.0:8443`. | Mended. The old one closes when the new one is there. Tried in a container. |
| A text put into `mail.password-file` by mistake reached the browser in an error. | Mended, for each setting that names a file with a secret. |
| Counting the articles of a buffer held up all of the storage. | Mended. |
| The plan of a change failed if gonn could not read the free space, so nobody could drop the change in the browser. | Mended. |
| If marking a buffer for removal failed, the page said that deleting it had. | Mended. |

## Spec

| Finding | What became of it |
|---|---|
| US-01: the paths of the site are missing. | Mended, also in the JSON of `gonn config show`. |
| US-05: what the last runs of the expiry and the check said is gone when their jobs are. | Mended. The journal keeps it. A job that somebody stopped is "stopped by" that account, and not a failure. |
| US-03: the page of a group does not say that the time it keeps articles is an estimate. | Mended. |

## Standards

| Finding | What became of it |
|---|---|
| The estimate of that time was made in `adminapi`, against ADR 0002. | Mended. It is in the storage. |
| Sizes, facts and the end of a job were written several times in the pages. | Mended. |

## Left

- **A port cannot go from one service to another in one reload.** The error says to change both in `site.yaml` and restart.
- **The save of other files can fail at the same last step.** Then the file is new and gonn goes on with the old state until `gonn reload`. The error says so. Nothing is lost.
- **An error of the YAML reader can quote the line of `site.yaml` that is wrong,** also in the browser. No secret belongs in that file.
- Text that somebody typed on a page is lost without a question on leaving it.
