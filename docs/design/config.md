---
status: living
---

# Config

This file documents the sonda config file: what it contains, how it
is read, and what it does not contain.

## Overview

- The config file lets an operator change settings on a live system
  without editing the service definitions.

- It is `$SONDA_ETC_PATH/config.toml` (`/etc/sonda/config.toml` on
  Linux). When `SONDA_ETC_PATH` is empty, no config file is read.

- The installed file lists every option, commented out at its default
  value.

## Sections

- Sections follow the component path (e.g., `[archive.ptnop]`,
  `[spool.gc]`), and key names use hyphens (e.g., `max-age`). A
  dotted path keeps working when siblings or children are added.

- Today the file contains:
  - `archive.ndt.max-days` and `archive.ptnop.max-days`, read by ETL;
  - `metrics.http.address`, `scan.dns.resolvers`, and
    `spool.gc.max-age`, read by scan.

## Precedence

- Code defaults, then the config file, then the command line flags.

- Because flags win, the service definitions (e.g., systemd units)
  pass no flags for the settings in the file.

- `scan.dns.resolvers` has no flag.

- Reading the defaults and reading a file are separate steps, so
  reading more than one file only means reading again. `sonda serve`,
  e.g., uses this to read the file of its own root.

## Errors

- A missing file is not an error: the defaults apply.

- Unknown keys are an error, so a typo does not silently fall back to
  the default.

- An empty `scan.dns.resolvers` is an error, because the actions could
  not resolve any name. Each entry must be an IP address and a port.

- Durations must be strings (e.g., `"6h"`): the TOML decoder would
  read a bare `6` as six nanoseconds.

- The daemons report config errors only after parsing the flags, so
  `--help` works as intended even with a broken file.

## What Is Not in the File

- Paths that the service definitions or the package scripts also use:
  the spool, the archive, the state, and the runtime directories.
  Changing them in the file alone would break the installation, so
  they are constants (or flags that the service definitions set).

- To relocate a directory on Linux, use a bind mount or a symlink.

## See Also

- [architecture](architecture.md)
- [etld](etld.md)
- [scand](scand.md)
