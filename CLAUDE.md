# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

sonda is an experimental Go network probe that periodically measures DNS, STUN, ndt7
download and upload speed, and other network properties. It stores the results in a local
spool, can archive them into daily files for later analysis, and exports Prometheus metrics.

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

Follow `docs/developer/conventions.md`.

## Writing Style

- Write commit messages, comments, and documentation in simple technical English:
  short sentences, common words, one term per concept, active voice.
- Prefer short bullet points to elaborate prose in documentation.
- Be factual: claims need a source (code, man page, measurement) unless they are
  common knowledge. Do not use sales language.
- Avoid em-dashes: use periods, commas, colons, or parentheses.

## Design Documents

- Design documents are an introduction: they MAY omit and simplify details, so that
  the reader can form a mental model.
- They MUST NOT state what the code contradicts.
- `docs/design/README.md` is the index: keep it in sync when adding, removing, or
  renaming a design document.
- `docs/developer/conventions.md` says when to read and update them.
