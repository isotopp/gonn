# Container image, versions and CI

Approved by the operator on 2026-12-17, and changed the same day: nothing for macOS is checked or built on GitHub ([why](#notes)).

## Problem statement

The production site will run gonn in rootless Podman on Linux, as the user `gonn`. Another task sets up that host; it needs an image to run. Today there is none. gonn also has no version numbers, so nobody could say which image a site runs, and nothing builds gonn apart from the operator's own machine.

Sources: [future work](../../future-work.md), the discussion with the operator on 2026-12-17.

## Out of scope

- Setting up the production host: the user, the file systems, the units, the firewall. That is the deployment task.
- Race, load and vulnerability runs in CI. They stay manual `make` targets.
- Moving the peer queues and the web readers' databases out of the site directory, and an option of `gonn init` for the storage path. Both came with [the next epic](../2026-12-17-data-out-of-etc/user-stories.md).
- Checks on macOS in CI, and a macOS binary as a release. The operator runs `make check` and `make build` on the Mac.
- A changelog, Docker Compose and Kubernetes examples.

## US-01 · Version numbers

As the operator, I can tell which release a binary is, and which of two is newer.

- A release is a git tag `vMAJOR.MINOR.PATCH` on `main`. The tag is the only place that holds the number; no file repeats it. The first is `v0.1.0`.
- While the major version is 0, a new minor version means that the operator has to do something, and a new patch version that replacing the binary or image is enough.
- `gonn version` prints the tag for a release. Between releases it prints what `git describe` gives, such as `v0.1.0-14-ga7d503b`. A build without git says `devel`, as today.
- The handbook says how to make a release and what the numbers mean.

**Completion evidence.** The output of `gonn version` from a tagged commit, from a later commit and without git.

## US-02 · CI checks every change

As the operator, I see on GitHub whether a change passes the checks, without running them myself.

- A push to `main` and every pull request run `make check` and `make web-test` on Linux. The jobs call the `Makefile`, so CI and the operator run the same thing.
- The number of parallel tests is set to suit the runner, with the existing `PARALLEL`.
- The Go version comes from `go.mod`.
- A newer push to a pull request cancels the older run.
- The workflow can only read the repository. Actions from outside GitHub, if any, are pinned to a commit.
- **If the tests do not fit, they leave CI.** The operator then runs `make check` before a tag, and CI only builds what US-04 publishes. They fit if a job takes at most 10 minutes and five runs in a row pass.

**Completion evidence.** Links to the five runs, with their times; a pull request with a failing test that CI reports.

## US-03 · An image that runs a site

As the operator, I can build an image with one command and run a site from it in rootless Podman.

- One `Containerfile` with two stages: the Go image builds gonn, and Alpine with CA certificates and time zone data runs it. The build needs neither npm nor Go modules from the network.
- `make image` builds it with Podman for the machine it runs on. `gonn version` in the image shows the same version and commit as a binary built by `make build`.
- The command is `gonn serve`. `podman run ... init` and `podman exec <name> gonn ...` work, since gonn is also the entry point and is in the path.
- The image sets `GONN_SITE=/etc/gonn/site` and no other gonn variable, because a variable beats `site.yaml` and would make `gonn config set` useless for that key.
- Two directories of the host are mounted: `/etc/gonn`, and `/var/spool/news` with `paths.storage: /var/spool/news/gonn`. Nothing is written anywhere else; the image runs with a read-only root file system.
- gonn runs as a user that is not root in the container. With `--userns=keep-id` every file on the host belongs to the host's user who runs Podman.
- `TZ` sets the time zone of the daily expiry. Every `GONN_*` setting works as it does outside a container.
- `podman stop` ends gonn cleanly, within the time the handbook gives it.

**Completion evidence.** A smoke test, `make image-test`, that starts a site on two fresh directories, posts and reads an article, stops, starts a new container on the same directories, and reads the article again. It also checks who owns the files. It runs in rootless Podman on Linux with XFS.

## US-04 · A tag publishes a release

As the operator, I push a version tag and get an image, and nothing is published otherwise.

- A tag `vMAJOR.MINOR.PATCH` starts the release; any other tag and any push to a branch publish nothing.
- The checks of US-02 and a smoke test of the image run first. If one fails, nothing is published. If the tests have left CI, the smoke test remains.
- The image goes to `ghcr.io/isotopp/gonn` for `linux/amd64` and `linux/arm64`, under one name. It gets the tags `0.1.0`, `0.1` and `latest`.
- The GitHub release of the tag names the image. There is no macOS image: containers run Linux, and Podman on a Mac runs the `arm64` one.
- No secret has to be set up: the workflow's own token may write packages and releases, and only the publishing job gets that right.
- After the operator has made the package public once, anybody can pull the image without an account.

**Completion evidence.** The release `v0.1.0`: both images pulled without a login and `gonn version` run in them.

## US-05 · The handbook shows a site in Podman

As an operator with a Linux server, I can go from an empty XFS file system to a running site in a container by following one chapter.

- The example is a rootless Podman under the user `gonn`, with `/var/spool/news` as an XFS file system of its own and `/etc/gonn` on the system disk.
- It covers the user and the directories, the XFS file system and its mount, pulling the image, `gonn init`, moving the storage directory to `/var/spool/news/gonn` and setting `paths.storage`, and a Quadlet unit that starts at boot.
- **Ports** are shown for transit, readers, the web apps and metrics: the listener variables beside the published ports in the unit, and what the host needs so that a rootless container can publish 119 and 563.
- The unit has the time to stop, a health check, and a network mode that keeps the clients' addresses, which gonn's login limits count by.
- It explains which settings belong in the unit and which in `site.yaml`, how to run `gonn` commands in the container, where the logs are, how to supply and renew a certificate, and how to upgrade to a new image.
- It says that `/etc/gonn` must be writable, that for now it also holds the peer queues and the web readers' databases, that its file system needs the free space of `GONN_MIN_FREE`, and that a backup has to cover both directories.
- The Quadlet file is in `docs/examples/`. The short container section in chapter 3 points to the new chapter.

**Completion evidence.** A log of the chapter followed from start to end on a fresh Linux machine with XFS, including a reboot, an upgrade to another image, and a client's address as gonn logs it.

## Shared definition of done

- `make check` passes on the merged result.
- Reference and handbook agree with the change.
- [`future-work.md`](../../future-work.md) no longer lists what is done.

## Notes

- **macOS was dropped on 2026-12-17,** by the operator's decision. GitHub had too few macOS machines: of five jobs started together, four were cancelled after 15 to 20 minutes without ever getting one, and others waited more than 20 minutes. A release must not depend on that.
- The operator approved the limit of US-02 with the stories: 10 minutes for a job, and five passing runs in a row. A check that fails now and then is worse than none.
- **Test time, measured 2026-12-17** on the Apple M5 Max, limited to 4 threads (`GOMAXPROCS=4`): the main test run takes 3:56 one test at a time and 1:14 with 4 in parallel; all tests passed both times. GitHub's runners have 4 slower cores on Linux and 3 on macOS, so parallel tests should stay on, at about 4 instead of 18. The time on a runner is not measured.
- **Cost.** GitHub's standard runners are free and without a limit of minutes for public repositories, macOS included; the Free plan runs 20 jobs at a time, 5 of them on macOS. Public packages are free.
- **Registry.** Nothing to set up before the first release, and no token to create. GitHub's documentation contradicts itself on whether the first image is public or private. If it is private, the operator changes it once in the package's settings on the web; that cannot be undone.
- **The storage path, tried 2026-12-17** on macOS without a container: after `gonn init`, moving `storage` to another directory and setting `paths.storage` to it is enough, and gonn starts and stops cleanly.
- **No code change is expected** in the daemon. The work is the build, the workflows and the handbook.
- The order: US-01, then US-02 and US-03 side by side, then US-04, then US-05.
