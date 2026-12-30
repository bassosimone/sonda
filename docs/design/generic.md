---
status: living
---

# Generic

This file documents `sonda serve`, which runs all the roles in a
single process, for systems where sonda has no dedicated packaging
(e.g., macOS and Windows).

## Overview

- `sonda serve` runs the servers and loops of the three roles in one
  process. The roles still communicate through the same Unix domain
  sockets.

- It shares the role policy with the daemons through the code groups
  (e.g., `scand.ScanLoop`), so the two ways of running sonda do not
  drift. See [architecture](architecture.md).

- `sonda` also includes the `sondactl` commands (e.g., `sonda jobs`),
  which find the sockets below the root directory.

- It is not part of the Linux package.

## Root Directory

- All the files live below a root directory: `$SONDA_ROOT_PATH` or,
  when it is empty, `$HOME/.sonda`.

- The root holds config, sockets, state, the spool, and the archive,
  so it cannot be a config directory (e.g., not `$HOME/.config`).

- The layout below the root mirrors the Linux package: `etc/sonda`,
  `run/sonda`, `usr/share/sonda`, `var/lib/sonda`, and
  `var/spool/sonda`. So the other
  design documents apply with these relative paths.

- `sonda serve` changes into the root, so the socket paths are
  relative and short (a Unix socket path has a small size limit).

## Defaults

- The binary embeds the default config and workflows (from
  `dist/generic`), which match those of the Linux package
  except for the comments.

- At every start, it replaces the default workflows in
  `usr/share/sonda/workflows`, so they follow the binary version.

- It creates `etc/sonda/config.toml` only when it does not exist,
  since the user edits it.

- The user's workflows and the state live at the same relative
  paths as on Linux.

## Lifecycle

- `sonda serve` checks the config before opening any socket, so a bad
  setting fails early.

- It refuses to start when sockets exist, since another instance may
  be running. Sockets only remain after a crash: `--force` removes
  them.

- It creates all the sockets before starting any loop, so the scan
  loop never dials a socket that does not exist yet.

- Any fatal error stops all the roles, and the process exits with
  status 1.

## What We Give Up

- There is no privilege separation: all the roles run as the user,
  with the same access to the network and to the files. This is the
  generic path; a platform can add isolation with its own mechanisms.

- The sockets are protected only by the permissions of the runtime
  directory (`run/sonda`, mode `0700`).

- There are no `sonda_slice_*` and `sonda_unit_*` metrics, since
  there is no systemd slice.

- HTTP `/metrics` is off by default. When the user sets
  `metrics.http.address`, no sandbox limits it to localhost, as
  systemd does on Linux, so the user should choose a loopback
  address. The `Host` check still applies.

## See Also

- [architecture](architecture.md)
- [config](config.md)
- [systemd](systemd.md)
