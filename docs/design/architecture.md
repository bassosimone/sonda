---
status: living
---

# Architecture

This file documents how the sonda code is divided into roles, how the
roles communicate, and what each role needs.

## Overview

- Three roles: measure, scan, and ETL (extract, transform, load).

- Each role is a set of servers and loops. The roles communicate only
  through Unix domain sockets and through the spool.

- The code does not depend on how the roles map to processes: on
  Linux, each role is a daemon; `sonda serve` runs all the roles in a
  single process, using the same sockets.

- The sockets are the boundaries between roles. A platform MAY enforce
  privilege separation along them, and the roles do not depend
  on whether it does.

## Roles

| Role    | Daemon           | Does                                    |
|---------|------------------|-----------------------------------------|
| ETL     | `sonda-etld`     | processing of the measurement results   |
| measure | `sonda-measured` | low-level measurements runner           |
| scan    | `sonda-scand`    | scan scheduler, runner, and coordinator |

- The design documents and the code groups (`internal/etld`,
  `internal/measured`, `internal/scand`) use the Linux daemon names
  as labels for the roles, also when a platform runs the roles in a
  single process.

- measure does not know about workflows or the spool: a client sends
  a request and receives a response.

- scan owns the spool: it mints the spanId, sends it to measure, which
  adds it to every event, and is the only role that writes spans.

- ETL only reads the spool. Scan tells it which spans to ingest and
  into which pipeline (e.g., `archive`).

## Sockets

| Socket                | Server     | Clients    | Protocol  | Purpose                        |
|-----------------------|------------|------------|-----------|--------------------------------|
| `measured/ndt.sock`   | measure    | scan       | `unixrpc` | run an ndt7 test               |
| `measured/ptnop.sock` | measure    | scan       | `unixrpc` | run a ptnop pipeline           |
| `etld/ingest.sock`    | ETL        | scan       | `unixrpc` | ingest a span                  |
| `etld/metrics.sock`   | ETL        | scan       | `unixrpc` | fetch Prometheus metrics       |
| `scand/control.sock`  | scan       | `sondactl` | HTTP      | change workflows, read journal |

- Paths are relative to the runtime directory (`/run/sonda` on Linux).

- `unixrpc`: a custom RPC that can transfer multiple entities within the
  same RPC message; we use it to transfer, e.g., events and HTTP response
  bodies as part of the same message.

- `sondactl` is a sonda CLI: it talks to the daemons through their
  sockets.

## Needs

What each role needs to do its job, regardless of the platform:

| Role    | Network                     | Writes            | Reads             |
|---------|-----------------------------|-------------------|-------------------|
| measure | internet                    | nothing           | nothing           |
| scan    | localhost only (`/metrics`) | spool, scan state | config, workflows |
| ETL     | none                        | archive           | config, spool     |

- Only measure parses untrusted input from the internet. It writes no
  files, so a compromised measure cannot alter stored data, except through
  the results it sends back to scan.

- ETL has no network: it receives work only through its Unix sockets.

## Packages

- `cmd/sonda-*`: one main per daemon. Each main reads like a script:
  it parses flags, reads the config, opens the sockets, and starts the
  servers and loops.

- `cmd/sondactl`: the client.

- `main.go`: `sonda`, whose `serve` subcommand runs all the roles in
  one process (not used on Linux systems). It also includes the
  client commands.

- `internal/etld`, `internal/measured`, `internal/scand`: one group
  per role. The group package holds the policy that its daemon main
  and `sonda serve` share (e.g., `measured.NdtMaxConns`,
  `etld.MaintainLoop`, `scand.ScanLoop`), to avoid drift.

- We group packages under the group that owns them: for RPC protocols,
  the server; for the spool, `scand`, which writes it.

- `internal/ndt`: ndt7 code that both measure and ETL use.

- Side effects (file system, network, environment, exit) go through
  `testable.Environ`, a struct of functions. Each main creates the
  real one and binds it to the context (`command.Main`), and the code
  reads it from the context, so a caller can replace any side effect
  (e.g., in a test).

- `internal/common`: code without a clear owner (e.g., `unixrpc`).
  Unlike the other groups, it never imports another group, since it
  is the foundation that the roles build on.

- Code that only makes sense for one engine carries the engine name
  (e.g., `ptnopdata`, `ndtprom`), so that adding an engine, as we did
  with ndt, adds packages next to the existing ones.

## See Also

- [concepts](concepts.md)
- [generic](generic.md)
- [systemd](systemd.md)
- [unixrpc](unixrpc.md)
