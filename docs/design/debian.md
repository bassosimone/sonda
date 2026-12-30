---
status: living
---

# Debian

This file documents how sonda is built, installed, upgraded, and
removed as a Debian package.

## Overview

- `scripts/makedeb.bash` builds the binaries, assembles the package
  tree from `dist/`, builds the package with `dpkg-deb`, and checks it
  with `lintian`.

- The package installs the daemons in `/usr/libexec/sonda`, the
  systemd units (see [systemd](systemd.md)), the config in
  `/etc/sonda`, the default workflows in `/usr/share/sonda/workflows`,
  the manual pages, a Grafana dashboard in `/usr/share/sonda/grafana`,
  and the GUI in `/usr/share/sonda/gui`.

- The package only suggests `gjs` and `gir1.2-webkit-6.0`, which the GUI
  needs, because most probes have no desktop.

- `/usr/bin/sondactl` is a shell script that sets `SONDA_DATA_PATH`,
  `SONDA_ETC_PATH`, and `SONDA_RUN_PATH`, and runs `/usr/libexec/sonda/sondactl`.

## Linking

We build with `CGO_ENABLED=0 -buildmode=pie`:

- A PIE lets the kernel randomize the load address (ASLR), which we
  want for a program that runs unattended as a network client.

- Without cgo, the binaries link no shared library, so the package
  depends on `libc6` only for `ld.so`.

- Costs: a lintian override (`shared-library-lacks-prerequisites`),
  and the Go internal linker emits PIEs only on amd64 and arm64.

## Installing and Upgrading

- The maintainer scripts adapt the snippets that `dh_installsystemd`
  generates, so the package behaves like other Debian packages with
  systemd units.

- `postinst` creates the `_sonda` system user and group, creates the
  directories of `tmpfiles.d/sonda.conf`, and enables and restarts the
  units.

- The units are enabled on the first installation only: an upgrade
  keeps what the administrator configured.

- Starting and stopping go through `deb-systemd-invoke`, which honors
  `policy-rc.d`, and the scripts skip systemd when it is not running
  (e.g., in a chroot).

- On upgrade, `postinst` also stops and forgets the units that older
  versions shipped.

- The config file is the only conffile, so dpkg keeps local edits on
  upgrade. The package ships the default workflows in
  `/usr/share/sonda/workflows`; `/etc/sonda/workflows`,
  holds the administrator's workflows, which are not conffiles
  and can be edited freely.

## Removing

- `apt remove` stops the units but keeps the data and the `_sonda`
  user.

- `apt purge` also removes `/var/spool/sonda`, `/var/lib/sonda`, and
  the `_sonda` user and group.

## Versioning

- The version is `git describe --tags` plus a UTC timestamp (e.g.,
  `0.3.0~20260828105453-1`).

- The `~` sorts before the bare version, so a later tagged release is
  an upgrade over the snapshots built before it.

- The package ships no Debian changelog: the history lives in git
  (another lintian override).

## Rejected Alternatives

- The Fedora style: `CGO_ENABLED=1` with the system linker, full RELRO,
  and no lazy binding (`-ldflags='-linkmode=external
  -extldflags=-Wl,-z,relro,-z,now'`).

## See Also

- [config](config.md)
- [generic](generic.md)
- [systemd](systemd.md)
