# Sonda

[![Go](https://github.com/bassosimone/sonda/actions/workflows/go.yml/badge.svg)](https://github.com/bassosimone/sonda/actions) [![Python](https://github.com/bassosimone/sonda/actions/workflows/python.yml/badge.svg)](https://github.com/bassosimone/sonda/actions) [![codecov](https://codecov.io/gh/bassosimone/sonda/branch/main/graph/badge.svg)](https://codecov.io/gh/bassosimone/sonda)

`sonda` is an experimental network probe that periodically measures DNS,
STUN, ndt7 download and upload speed, and other network properties. It
stores the results in a local spool, can archive them into daily files
for later analysis, and exports Prometheus metrics.

sonda is a prototype: expect breaking changes. On Linux, it is a set
of daemons that the Debian package installs as `systemd` services. On
other systems, `sonda serve` is an experimental single binary that
runs all the daemons in one process.

## Quick Start

If you are already familiar with building and installing the Debian
package, here is a quick refresher for the procedure:

<!-- keep in sync with docs/developer/building.md, "Prerequisites" and
"Building the Debian Package", and docs/user/debian.md, "Installing" -->

```sh
sudo apt install git lintian make
git clone https://github.com/bassosimone/sonda
cd sonda
./scripts/makedeb.bash
sudo apt install ./sonda_<version>_<arch>.deb

systemctl status 'sonda-*'

# the workflows are disabled by default
# (`sudo` is not needed if you are in the `_sonda` group)
sudo sondactl enable dns.yml
sudo sondactl enable ndt.yml
sudo sondactl enable web.yml
```

You also need Go, at the version that [go.mod](go.mod) requires.

Otherwise, read the [user documentation](docs/user/README.md).

## Documentation

<!-- keep in sync with docs/README.md -->

- *users*: see the [user documentation](docs/user/README.md);
  on an installed system, see `man 7 sonda`

- *developers*: see the [developer documentation](docs/developer/README.md)

- *everyone*: see the [design documents](docs/design/README.md) for how
  sonda works and why

- *contributors* (including AI agents): see [CLAUDE.md](CLAUDE.md) and
  the [conventions](docs/developer/conventions.md)

## Repository Layout

- `cmd/`: the daemons (`sonda-etld`, `sonda-measured`, `sonda-scand`)
  and `sondactl`

- `internal/`: the packages that the binaries use

- `main.go`, `serve.go`: `sonda`, the single binary for other systems

- `dist/systemd/`: the files of the Debian package, at their installed
  paths; also the development tree that `make` and `bin/sondarc` use

- `dist/generic/`: the default files that `sonda serve` writes; also
  the root directory that `bin/sonda` uses

- `dist/debian/`: Debian packaging (control file, maintainer scripts,
  lintian overrides)

- `bin/`: wrappers that run sonda from the development tree

- `scripts/`: building the package, the changelog, and the explorer

- `research/`: the metrics explorer

- `docs/`: documentation

## License

```
SPDX-License-Identifier: GPL-3.0-or-later
```
