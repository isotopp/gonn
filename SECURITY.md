# Security policy

## Report a vulnerability

Please report it privately: [open a report on GitHub](https://github.com/isotopp/gonn/security/advisories/new). You need a GitHub account. Only you and the maintainers can read the report.

Do not describe a vulnerability in a public issue or pull request before a fix is released.

Several findings can go into one report if they belong together. Otherwise, please send one report for each, so that each can be fixed and published on its own.

## What to put in

- the version (`gonn version`) or the commit you looked at
- the file and function, or the command, listener or URL
- who can use it: anyone on the network, a peer, a reader, an admin, or a local user
- what they gain or break
- how to reproduce it, or a statement that you found it by reading the code and did not try it

Test only against a site of your own.

## Which versions get fixes

Only the latest release. Fixes come in a new release, and the [changelog](CHANGELOG.md) names them.

## What counts as a vulnerability

[Chapter 15 of the handbook](docs/handbook/15-security.md) says who can reach what on a site, and with which credential. If gonn lets somebody do more than it says there, that is a vulnerability. Ideas for making gonn harder to attack are welcome too, in the same place.
