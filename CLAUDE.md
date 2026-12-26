# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

sonda is an experimental Go CLI probe that periodically measures DNS, STUN, and other
network properties, storing structured results in a local spool for later analysis.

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

The root `main.go` is the deprecated `sonda` dispatcher. Its only remaining plugin is
`sonda measure-ptnop`, which runs `sondactl debug ptnop`.

Side effects (filesystem, exec, stdio, `os.Exit`) are abstracted through `internal/common/testable/`.

## Conventions

- `len(x) <= 0` rather than `== 0` for emptiness checks.
