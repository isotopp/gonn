# gonn

Build the executable with `go build -mod=vendor -o gonn .`.

Initialize a site and run it in the foreground.

```sh
./gonn init --site ./news
./gonn serve --site ./news
```

Initialization generates a self-signed certificate for localhost. To use an existing PEM certificate chain and private key, pass both `--tls-cert` and `--tls-key` to `gonn init`.

Use the same site directory when administering the daemon from another terminal.

```sh
./gonn stats --site ./news
./gonn operator config show --site ./news
./gonn operator config set --site ./news transit.implicit-tls 127.0.0.1:1563
```

Use operator commands for routine changes. To apply a manual edit to `site.yaml`, run `gonn reload --site ./news`. A failed reload preserves the running settings. Changes to paths under `paths` take effect after a restart.

Run administrative commands as the daemon's OS user. The default control socket is `run/control.sock` inside the site directory. If you configure a different socket path, its parent directory must exist, belong to the daemon user, and allow access only to that user.
