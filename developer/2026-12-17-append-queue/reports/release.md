# Release v0.3.0

Done 2026-12-17. [`v0.3.0`](https://github.com/isotopp/gonn/releases/tag/v0.3.0) is out, from commit `840a0e3`, the merge of this epic. It has a new minor version, because the queues have other files: what waits in an SQLite queue is not sent.

- `make check` passed on a Mac and in [GitHub's run](https://github.com/isotopp/gonn/actions/runs/50124345241) for the tagged commit. `make vulncheck` passed on the branch before the merge; after that only the version in the documents changed.
- [The release run](https://github.com/isotopp/gonn/actions/runs/50125183698) passed in all its jobs at the first try.
- `ghcr.io/isotopp/gonn:0.3.0`, pulled without a login, prints `gonn v0.3.0` on Linux (amd64). The release run started the images for amd64 and arm64.
- At the release, `0.3.0`, `0.3` and `latest` named the same image, `sha256:8b92b99e08d7...`.

After the release, `TestIHAVESettlesOnlyTerminalReplies` was seen to fail once. The fault was in the test, which counted before the last replies were in. The fix is on `main` and changes no code of gonn.
