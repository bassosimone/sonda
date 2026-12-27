# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

sonda is an experimental Go network probe that periodically measures DNS, STUN, ndt7
download and upload speed, and other network properties. It stores the results in a local
spool, archives them into daily files for later analysis, and exports Prometheus metrics.

## Build and Test Commands

To build (the binaries go to `dist/systemd/usr/libexec/sonda/`):

```bash
make
```

To test:

```bash
go test -race ./...
```

To run the daemons from the development tree (needs a systemd user session):

```bash
./bin/sondarc start    # also: logs, status, stop
./bin/sondactl --help
```

Packaging is handled by `scripts/makedeb.bash`.

## Architecture

sonda is a set of daemons (`cmd/sonda-etld`, `cmd/sonda-measured`, `cmd/sonda-scand`)
that communicate over Unix domain sockets, plus `cmd/sondactl`, the client that controls
and debugs them. See `sonda(7)` in `dist/systemd/usr/share/man/man7/`.

The root `main.go` is `sonda`, an experimental single binary for systems other than
Linux. It is not part of the Linux package. Its `serve` subcommand runs all the daemons in
a single process, using a root directory whose layout mirrors the Linux package.

Side effects (filesystem, exec, stdio, `os.Exit`) are abstracted through `internal/common/testable/`.

## Conventions

- `len(x) <= 0` rather than `== 0` for emptiness checks.
- `dist/generic/etc/sonda` holds the defaults for `sonda serve`. Keep its
  workflow steps, cadences, triggers, and config keys in sync with `dist/systemd/etc/sonda`;
  only the comments differ, because they describe a different layout. Likewise, the
  directories that `serve.go` creates mirror `dist/systemd/usr/lib/tmpfiles.d/sonda.conf`.

## Design Documents

- Design documents are an introduction: they MAY omit and simplify details, so that
  the reader can form a mental model.
- They MUST NOT state what the code contradicts.
- `docs/design/README.md` is the index: keep it in sync when adding, removing, or
  renaming a design document.
- Before changing code, read the design documents that cover it. When a change alters
  what a design document says, update the document in the same change.
- Comments in code and in `dist/` refer to design documents by path (e.g.,
  `docs/design/config.md`), so a search finds them when a document is renamed.
