# Generic

This file explains how to run sonda on systems other than Debian and
Ubuntu (e.g., macOS, OpenBSD, and Windows). See
[generic](../design/generic.md) for how `sonda serve` works and what it
gives up.

## Status

- On these systems, sonda is experimental: there is no package, and
  no integration with the service manager of the system (e.g.,
  sonda does not start at login).

- We run `sonda serve` on Linux. We tested it on OpenBSD. We have
  not tested it on macOS or Windows.

## Building

- Build from a source checkout, with Go at the version that `go.mod`
  requires (see [building](../developer/building.md)):

  ```sh
  go build .
  ```

- This writes `sonda` (`sonda.exe` on Windows) into the current
  directory.

## Running

```sh
./sonda serve
```

(On Windows: `.\sonda.exe serve`.)

- The workflows are disabled by default, so sonda does not measure
  yet. Enable the ones you want from another terminal (see
  [workflows](workflows.md)):

  ```sh
  ./sonda enable dns.yml
  ./sonda enable ndt.yml
  ./sonda enable web.yml
  ```

- sonda keeps all its files in `.sonda` inside your home directory
  (`$HOME/.sonda`; on Windows, `%USERPROFILE%\.sonda`), or in
  `$SONDA_ROOT_PATH` when it is set. The layout mirrors the Debian
  package: `etc/sonda`, `run/sonda`, `var/lib/sonda`, and
  `var/spool/sonda`.

- It runs in the foreground and logs to the standard error. Press
  Ctrl-C to stop it.

- After a crash, the sockets remain, and `serve` refuses to start.
  Use `--force` to remove them.

## Configuring

- Edit `$HOME/.sonda/etc/sonda/config.toml`. sonda creates it at the
  first start, and does not overwrite it later.

- Do not edit the default workflows in
  `$HOME/.sonda/usr/share/sonda/workflows`: sonda replaces them at
  every start. Write your workflows in `$HOME/.sonda/etc/sonda/workflows`
  instead (see [workflows](workflows.md), without `sudo`). A file there
  with the same name as a default replaces it.

- The metrics over HTTP are off by default. If you enable them, use
  a loopback address (e.g., `127.0.0.1:9774`): unlike on Linux, no
  sandbox limits sonda to localhost.

## Controlling

- While `serve` runs, use the other `sonda` commands from another
  terminal, for example:

  ```sh
  ./sonda journal -f
  ```

- They are the `sondactl` commands. See `sondactl(1)` and
  [workflows](workflows.md), and replace `sondactl` with `./sonda`.

- If you set `SONDA_ROOT_PATH` for `serve`, set it to the same value
  for the other commands.
