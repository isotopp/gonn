# Code review of the container-image epic

Reviewed on 2026-12-17: `0605e33..526b734`, T-01 to T-05. Two reviewers read it independently: against the project's standards, and against the stories and tickets. The worst finding, in both, is R1. Nothing was published yet, so none of this did harm.

## Standards

| # | Finding | Resolution |
|---|---|---|
| R1 | The release takes any error of the registry or of `gh` for "not published yet", and could then replace a version | Fixed. Only the answers "manifest unknown" and "release not found" count, as `ghcr.io` and GitHub gave them in a trial. Anything else stops the release |
| R2 | Chapter 16: "If anything fails, it publishes nothing" is not true once publishing has begun | Fixed |
| R3 | `make image` does nothing if a file named `image` exists | Fixed |
| R4 | A tag such as `v1$(command)` runs the command in `make build` and `make image`. A release refuses such a tag before | Fixed: only letters, digits and `.+_-` are kept. Tried with such a tag |
| R5 | In the workflow, a pipe hides the failure of its first command; the user's name is pasted into the script | Fixed |
| R6 | The daemon tests miss changes to `web/embed.go` and `web/start`, and can report an old pass | Fixed |
| R7 | `make image-test` ignores `PODMAN`; `given` and `commit` in `version.go` are unclear; `COMMIT` with a space breaks `make build` | Fixed. `PODMAN` is gone |
| R8 | The image and its handbook text came in two commits | Kept: both are in T-03, and were merged together |
| R9 | The example unit repeats explanations of chapter 18 | Kept: operators copy the file without the chapter |
| R10 | Actions are named by major version, not by commit | Kept: all are GitHub's own. The stories ask for a commit only for others |

## Stories

| # | Finding | Resolution |
|---|---|---|
| P1 | R1 again: "A published version is never replaced" | Fixed |
| P2 | Two releases at once can leave `latest` on the older one | Fixed: one release at a time |
| P3 | podman and skopeo may not share the login | Fixed: both get the same file |
| P4 | US-02: no pull request was tried | Tried with [the epic's own](https://github.com/isotopp/gonn/pull/1): it starts both checks, and a newer push ends the older run |
| P5 | T-05: claims about SELinux and firewalld were not tried | Tried on AlmaLinux 9.9, see [T-05](reports/T-05.md#tried-on-almalinux-with-selinux) |
| P6 | US-01, "no file repeats it": the unit and chapter 18 name `0.1.0` | Kept: an example needs a number, and that version stays available |
| P7 | `TestDiskFullAgainAndAgain` no longer limits a read to one second, which the article-store review had asked for | Kept, **for the operator to confirm**. The limit failed on a slow machine without a fault in gonn ([T-02](reports/T-02.md#two-faults-in-the-tests)). The test still fails if reads stop while the disk is full |

## After the review

The first full run on the pull request failed, rightly: GitHub tests the branch merged with `main`, where the web-versions epic had landed since. gonn now has `docs/` inside its binary, so the image could no longer be built without it, and a new scan of public pages did not know `ghcr.io`. Both are fixed with the merge of `main` into this branch.
