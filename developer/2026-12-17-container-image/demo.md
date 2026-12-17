# Demo

Four short parts. Part 1 to 3 need only a checkout of `epic/container-image`, Go, Git and Podman. Part 4 needs `v0.1.0` to be published (T-06).

## 1. Version numbers

```sh
make build && ./gonn version
```

Before the first tag it prints the commit, such as `gonn 526b734`. In a copy with a tag:

```sh
git clone -q . /tmp/gonn-demo && cd /tmp/gonn-demo
git tag -a v0.1.0 -m demo && make build && ./gonn version   # gonn v0.1.0
git commit -q --allow-empty -m x && make build && ./gonn version   # gonn v0.1.0-1-g...
cd - && rm -rf /tmp/gonn-demo
```

## 2. The image

```sh
make image         # localhost/gonn:latest, for this machine
make image-test    # a site on fresh directories: post, stop, start again, read
podman run --rm localhost/gonn:latest version
```

## 3. CI and the release

- The checks of the pull request are on its page. Both jobs pass.
- A bad tag is refused: `git tag v1.2 && .github/release-tag.sh v1.2 main; git tag -d v1.2` prints `v1.2 is not a version of the form vMAJOR.MINOR.PATCH`.
- Once the workflow is on `main`, `gh workflow run release --ref main` does everything except publish.

## 4. A site on a server

1. Make the release, by ["Making a release" in chapter 16](../../docs/handbook/16-upgrading.md#making-a-release).
2. Follow [chapter 18](../../docs/handbook/18-containers.md) on the server. With SELinux and firewalld, as on kvm.koehntopp.de, use its sections on both.
3. Reboot. Without a login, `ps -u gonn` shows `gonn serve`, and readers reach port 563 from another machine.

## Runs

| Part | Result |
|---|---|
| 1 and 2 | T-01 and T-03; `make image-test` on macOS, server.local, kvm.koehntopp.de and GitHub |
| 3 | Dry runs and a rehearsal of publishing, see [T-04](reports/T-04.md) |
| 4 | Chapter 18 from an empty disk over a reboot to an upgrade, on Ubuntu 26.04 and on AlmaLinux 9.9, with images loaded by hand ([T-05](reports/T-05.md)). **Waits for the operator:** the release itself, pulling from `ghcr.io`, and the real server |
