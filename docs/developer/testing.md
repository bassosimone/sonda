# Testing

This file explains how to try a change on your machine. See
[building](building.md) for building the binaries first.

## Development Trees

- `dist/systemd` mirrors the layout of the Debian package (`etc`,
  `run`, `usr`, `var`). The daemons run from there, as your user, and
  write their data there.

- `dist/generic` is the root directory of `sonda serve` (see
  [generic](../design/generic.md)).

- The `.gitignore` files in both trees ignore the data that the
  daemons write.

## Running the Daemons

`bin/sondarc` runs the daemons in `dist/systemd`, as transient units
of your systemd user session (`systemd-run --user`):

```sh
./bin/sondarc start
./bin/sondarc status
./bin/sondarc logs
./bin/sondarc stop
```

- The units belong to the `sonda-dev.slice` slice, so `stop` stops
  all of them.

- These units do not use the hardening of the Debian package units
  (e.g., `PrivateNetwork=yes` for etld). To test the hardening,
  install the package (see below).

- `bin/sondactl` runs `sondactl` against these daemons, e.g.:

  ```sh
  ./bin/sondactl debug ndt
  ./bin/sondactl debug metrics
  ```

## Running `sonda serve`

`bin/sonda` runs `./sonda` with `dist/generic` as the root directory:

```sh
./bin/sonda serve
```

- It runs in the foreground and logs to the standard error. Press
  Ctrl-C to stop it.

- After a crash, the sockets remain, and `serve` refuses to start.
  Use `--force` to remove them.

## Installing the Package

To test the package on a Debian or Ubuntu machine:

```sh
sudo apt install ./sonda_<version>_<arch>.deb
```

- `apt` also installs the dependencies (`adduser`, `libc6`, and
  `systemd`), which `dpkg -i` would not.

- Use `journalctl -u 'sonda-*'` for the logs.

- To use `sondactl`, run it with `sudo` or add your user to the
  `_sonda` group (see [systemd](../design/systemd.md)).

## Smoke Testing

The commands below use `bin/sondactl`, which talks to the daemons of
`dist/systemd`. With the package, use `sondactl`.

- Run a single ptnop measurement:

  ```sh
  ./bin/sondactl debug ptnop --pipeline dns-over-udp \
      --addr-port 1.1.1.1:53 --dns-query-name www.example.com
  ```

- Run an ndt7 test (about 20 seconds of traffic):

  ```sh
  ./bin/sondactl debug ndt
  ```

- Print the metrics:

  ```sh
  ./bin/sondactl debug metrics
  ```

- `-n` (`--dry-run`) prints the request of `debug ptnop` and
  `debug ndt` without sending it.

- `debug` prints the events and writes nothing into the spool: only
  the workflows of scan do.

Then check that (paths relative to the tree, e.g., `dist/systemd`):

- The logs contain no `level=ERROR` lines after the startup.

- The workflows run soon after the first start: with no saved state,
  every workflow is due, including the daily ndt test. Later runs
  follow the cadence (e.g., `@frequent` runs every 5 minutes on
  average).

- Spans appear under `var/spool/sonda/ptnop/` and
  `var/spool/sonda/ndt/`.

- `sonda_ptnop_spans_total` and `sonda_ndt_tests_total` grow in the
  metrics.

- The default workflows do not archive, so `var/lib/sonda/archive/`
  stays empty. To test the archive, copy a workflow from
  `etc/sonda/scan/` to `var/lib/sonda/scan/` and enable the `archive`
  trigger in the copy: a file there overrides the file with the same
  name in `etc/sonda/scan/`, and `git` ignores it.
