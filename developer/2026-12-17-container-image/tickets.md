# Container image, versions and CI: tickets

Approved by the operator on 2026-12-17. Changed the same day, by the operator's decision: no checks and no binary for macOS on GitHub. Derived from the approved [user stories](user-stories.md).

```mermaid
flowchart TB
  T01["T-01 Version numbers"]
  T02["T-02 CI checks"]
  T03["T-03 Image and smoke test"]
  T04["T-04 Release workflow, with a dry run"]
  T05["T-05 Handbook chapter and Quadlet example"]
  T06["T-06 Release v0.1.0"]
  T01 --> T02
  T01 --> T03
  T02 --> T04
  T03 --> T04
  T03 --> T05
  T04 --> T06
  T05 --> T06
```

## Integration

- Integration branch: `epic/container-image`, from `claude/gonn-docker-deployment-plan-0f41a1`.
- Starting commit: `0605e33`, which adds this plan.
- After T-01, T-02 and T-03 can run in parallel. Once both have merged, T-04 and T-05 can too.
- Shared files without a dependency: T-02 and T-03 both may touch `README.md`, T-04 and T-05 both chapter 16. The second to merge resolves the conflict.
- The code review and the merge to `main` come after T-05 and before T-06, because a release is a tag on `main`.

| Ticket | Status | Merge commit |
|---|---|---|
| T-01 | merged, verified | `1432739` |
| T-02 | merged, verified | `f993900` |
| T-03 | merged, verified | `1d065b5` |
| T-04 | merged, verified | `06e45b4` |
| T-05 | merged, verified | `dea5378` |
| T-06 | done, [report](reports/T-06.md) | tag `v0.1.0` on `9fd624f` |

## What leaves this machine

Approval of this plan covers the first two. The others are asked for when they come up.

- **T-02 and T-04:** pushing `epic/container-image` and short-lived test branches to GitHub, and one draft pull request, so that the workflows run. Nothing is published.
- **T-03 and T-05:** running the image on `server.local`, in directories of its own below `/export/gonn`.
- **T-05:** steps on that server that need root (a user, a sysctl, a mount, a reboot). The operator runs them or names a machine where they may be run.
- **The merge to `main`**, and pushing it.
- **T-06:** pushing the tag `v0.1.0`, which publishes. Making the package public is a step of the operator on the web, and cannot be undone.

## Definition of done, for every ticket

- The acceptance criteria hold, with the evidence the ticket names.
- Go code is written test first. `make check` passes on the ticket's branch and on the merged result, and takes no longer than before.
- Workflows, the `Containerfile` and documentation get no Go tests of their own; the runs named as evidence verify them.
- Documentation changes with the thing it describes.
- A report is committed as `reports/T-nn.md` and merged with the work.

## T-01 · Version numbers

**Story:** US-01. **Prerequisites:** none.

**Outcome.** A build knows its release, and the operator knows how releases are numbered.

- The Makefile asks `git describe` only for tags that begin with `v` and a digit, so another tag cannot become a version.
- The commit can be given to a build as the version can, for a build without the repository, such as the one in the image. `gonn version` prints it when Go recorded none. What Go recorded comes first.
- Chapter 16 has the rule for the numbers and how to make a release. `README.md` points to it.
- No tag is made here; until T-06 a build prints the commit, as today.

**Tests.** The output with a recorded commit, with a given one, with both and with neither.

**Evidence.** In a throwaway clone: `make build` at a tagged commit, one commit later, with a tag that is no version, and without git.

## T-02 · CI checks

**Story:** US-02. **Prerequisites:** T-01.

**Outcome.** GitHub runs the checks for each pull request and each push to `main`.

- One workflow with two jobs on Linux: `make check` and `make web-test`. The release workflow can call it, so the checks are written down once.
- Go comes from `go.mod`, Node.js in the version `README.md` names. `PARALLEL` starts at 4 and is set from the measurement.
- A newer push to a pull request cancels the older run; runs on `main` are not cancelled.
- The workflow has read permission only. A job stops after 15 minutes.
- A test that fails only on a runner is looked into. A fault in the test or in gonn is fixed; waiting longer or trying again is no fix.
- **Decision:** five runs in a row, each job at most 10 minutes. If that is not reached, the `make check` job goes, and the report and chapter 16 say that the operator runs `make check` before a tag. `make web-test` stays if it passes.
- `README.md` no longer says that there is no CI.

**Evidence.** Links to the five runs with their times, and to a run on a test branch where a broken test makes the job fail.

## T-03 · Image and smoke test

**Story:** US-03. **Prerequisites:** T-01.

**Outcome.** `make image` builds an image that runs a site, and `make image-test` shows that it does.

- All criteria of US-03. The base images are named by version and digest. `.dockerignore` leaves out everything the build does not need.
- The compiler runs on the building machine's own architecture for either target, so that an `amd64` image builds on an `arm64` Mac without emulation.
- The image has the labels for source, version, commit and license.
- The smoke test is a Go test in `tests/` that is skipped unless it is given an image, as the load tests are, so `make check` does not need Podman. It uses the existing NNTP helpers against the published ports.
- It covers: `init`, storage moved to the second mount, start with a read-only root file system, a reader's post, a clean stop, a new container on the same directories, the same article read again, `gonn config set` that takes effect, the owner of every file, and that nothing was written outside the two mounts.
- The container section of chapter 3 is corrected where the image makes it wrong. The full text is T-05.

**Evidence.** The test passes in Podman on the Mac (`arm64`) and in rootless Podman on Linux with XFS (`amd64`). The report has the size of the image and the time a stop takes.

## T-04 · Release workflow, with a dry run

**Story:** US-04. **Prerequisites:** T-02, T-03.

**Outcome.** A version tag publishes a release, and the way there can be tried without publishing.

- All criteria of US-04, apart from what only the first release can show (T-06).
- The image for each architecture is built and tested on a runner of that architecture. What was tested is what gets published, not a second build.
- A tag that is not `vMAJOR.MINOR.PATCH`, or whose commit is not on `main`, ends the workflow with an error before anything is published.
- Only the last job may write packages and releases. It runs when all others have passed.
- Started by hand, the workflow does everything except publish.
- If T-02 took the tests out of CI, the workflow does not call them.

**Evidence.** A dry run with its time and the built files; `gonn version` from both images. The check of the tag's form, run against good and bad names.

## T-05 · Handbook chapter and Quadlet example

**Story:** US-05. **Prerequisites:** T-03.

**Outcome.** Chapter 18, "Running in a container", takes an operator from an empty XFS file system to a running site.

- All criteria of US-05. The Quadlet unit is `docs/examples/quadlet/gonn.container`.
- Each claim about Podman is tried, not taken from memory, above all: publishing ports below 1024 without root, the owner of files with `--userns=keep-id`, the client's address as gonn sees it, the time to stop, and the health check.
- Chapters 3, 4, 12, 13 and 16 get a sentence and a link where a container differs, not a second copy of the text.
- The gap "a container image" goes from `docs/README.md`, and the handbook's contents and the index list the chapter and the example.
- Until T-06 the chapter is tried with an image built by T-03 and loaded by hand. The text names the published one.

**Evidence.** A log of the chapter followed on Linux with XFS, with a reboot, a change to another image, and a client's address in gonn's log.

## T-06 · Release v0.1.0

**Story:** US-01, US-04, US-05. **Prerequisites:** T-04, T-05, the code review, and the merge to `main`.

**Outcome.** The first release is out, and anybody can pull it.

- With the operator's go-ahead, `v0.1.0` is tagged on `main` and pushed.
- The operator makes the package public if it is not.
- If the release fails halfway, the cause is fixed and the next patch version is tagged. A published version is never replaced.
- The line for pulling the image in chapter 18 works as printed.
- `future-work.md` loses the epic.

**Evidence.** Both images pulled without a login, and `gonn version` in each prints `v0.1.0`. The tags `0.1.0`, `0.1` and `latest` name the same image.

## Notes

- **The demo** of the epic is chapter 18 itself plus the release steps of chapter 16; `demo.md` will point to them and record the run.
- **`latest`** is simply the newest release. If an older line ever gets a patch, the rule needs another look.
- **Compared with the old list of questions** in future work, the smoke test replaces a run of the image against the INN fixture: the binary in the image is the one the relay tests already cover, and the image adds only paths, users and ports.
- **The size of the epic.** No change to the daemon is planned. If T-03 or T-05 finds that gonn needs one, the plan comes back for approval.
