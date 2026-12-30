---
status: living
---

# systemd

This file documents how Linux runs the roles with systemd, and how
systemd enforces what each role needs.

## Overview

- Each role is a daemon with its own service unit:

| Role    | Unit                     |
|---------|--------------------------|
| ETL     | `sonda-etld.service`     |
| measure | `sonda-measured.service` |
| scan    | `sonda-scand.service`    |

- All the units run in `system-sonda.slice`, so systemd accounts for
  the resources of sonda as a whole. ETL exports this usage as the
  `sonda_slice_*` metrics, and that of each unit as the
  `sonda_unit_*` metrics.

- All the units run as the `_sonda` user and group, and restart on
  failure.

- `sonda-scand.service` starts after the other two daemons, which it
  needs to run the workflows.

## Enforcing the Needs

The units enforce the needs that [architecture](architecture.md)
lists for each role:

| Role    | Network                                     | Writes                                    |
|---------|---------------------------------------------|-------------------------------------------|
| ETL     | none (`PrivateNetwork=yes`)                 | `/var/lib/sonda/archive`                  |
| measure | unrestricted                                | nothing                                   |
| scan    | localhost only (`IPAddressAllow=localhost`) | `/var/lib/sonda/scan`, `/var/spool/sonda` |

- `ProtectSystem=strict` makes the file system read-only, and
  `ReadWritePaths=` lists the exceptions above.

- Every unit also drops all capabilities and applies the same
  hardening directives (e.g., `NoNewPrivileges=yes`,
  `PrivateDevices=yes`, `SystemCallFilter=@system-service`).

- ETL runs with `Nice=10` and `IOSchedulingClass=idle`, so it does
  not compete with the measurements for CPU and I/O.

## Sockets

- Each daemon gets a runtime directory from systemd
  (`/run/sonda/etld`, `/run/sonda/measured`, `/run/sonda/scand`), with
  mode `0750`, and creates its sockets there.

- systemd removes the runtime directory when the unit stops, so a
  restart never finds stale sockets.

- The units set `UMask=0007`, so the sockets are group writable, and
  members of the `_sonda` group can use `sondactl`. This lets them
  start measurements, disable workflows, and read the results. The
  package adds no user to the group, so membership is a choice of the
  administrator, and the group is a gate that `curl` and `dig` do not
  have: what a member can do is no more dangerous than what those
  tools already allow.

## Directories

- `tmpfiles.d/sonda.conf` creates the spool, the archive, and the scan
  state directories, owned by `_sonda` with mode `2750`.

- The setgid bit keeps new files in the `_sonda` group, so members of
  the group can read the spool and the archive.

## Alternatives

- One user per role, with file permissions instead of the sandbox
  separating the roles: possible, but today the three roles share
  `_sonda`, and the unit directives provide the separation.

## See Also

- [architecture](architecture.md)
- [config](config.md)
- [generic](generic.md)
