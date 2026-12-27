# Sonda

[![Go](https://github.com/bassosimone/sonda/actions/workflows/go.yml/badge.svg)](https://github.com/bassosimone/sonda/actions) [![Python](https://github.com/bassosimone/sonda/actions/workflows/python.yml/badge.svg)](https://github.com/bassosimone/sonda/actions) [![codecov](https://codecov.io/gh/bassosimone/sonda/branch/main/graph/badge.svg)](https://codecov.io/gh/bassosimone/sonda)

`sonda` is an experimental network probe that periodically measures DNS,
STUN, ndt7 download and upload speed, and other network properties. It
stores the results in a local spool, archives them into daily files for
later analysis, and exports Prometheus metrics.

## Install

You need the go version specified in [go.mod](go.mod).

Installing via `go install github.com/bassosimone/sonda@latest` is
currently not supported. You should not do that: sonda is a set
of daemons and needs the Debian package layout.

The only supported installation path is via the Debian package.

### Debian package

On Debian/Ubuntu, you can build a `.deb` from a source checkout and
install it with `dpkg`. There is no public APT repository; the
package is something you produce locally and install once.

```bash
git clone https://github.com/bassosimone/sonda
cd sonda
./scripts/makedeb.bash
sudo dpkg -i sonda_*.deb
```

The package installs a main daemon (`sonda-scand.service`) that
periodically runs scans and removes old spool entries; it also installs
a set of supporting daemons. If `dpkg -i` complains about missing
runtime dependencies, run `sudo apt-get -f install` to pull them in.

## Local Development (Linux)

You need the go version specified in [go.mod](go.mod).

Build using `make`. This command compiles `sondactl` and the sonda
daemons inside the `./dist/systemd` development tree.

To start the sonda daemons for local development, use:

```sh
./bin/sondarc start
```

To interact with the locally running daemons, use:

```sh
./bin/sondactl
```

Use `./bin/sondactl --help` to get help.

Use `./bin/sondarc stop` to stop the running daemons.

## Metrics Explorer

A [Streamlit](https://streamlit.io/) app for browsing collected metrics
lives in `research/explorer.py`. To run it:

```bash
uv run streamlit run research/explorer.py [-- [--archive-dir DIR] [--qoe-dir DIR]]
```

It reads the ptnop archive (default: `/var/lib/sonda/archive/ptnop`) and
the historical qoe Parquet files (default: `/var/lib/sonda/metrics/qoe`).
When both contain a span, it uses the archive. Pass an empty string to
skip a source.

## License

```
SPDX-License-Identifier: GPL-3.0-or-later
```

## Direct Dependencies

### Go

- [github.com/bassosimone/closepool](https://pkg.go.dev/github.com/bassosimone/closepool)
- [github.com/bassosimone/deferexit](https://pkg.go.dev/github.com/bassosimone/deferexit)
- [github.com/bassosimone/dnscodec](https://pkg.go.dev/github.com/bassosimone/dnscodec)
- [github.com/bassosimone/llws](https://pkg.go.dev/github.com/bassosimone/llws)
- [github.com/bassosimone/ptnop](https://pkg.go.dev/github.com/bassosimone/ptnop)
- [github.com/bassosimone/runtimex](https://pkg.go.dev/github.com/bassosimone/runtimex)
- [github.com/bassosimone/safeconn](https://pkg.go.dev/github.com/bassosimone/safeconn)
- [github.com/bassosimone/sockopt](https://pkg.go.dev/github.com/bassosimone/sockopt)
- [github.com/bassosimone/vclip](https://pkg.go.dev/github.com/bassosimone/vclip)
- [github.com/bassosimone/vflag](https://pkg.go.dev/github.com/bassosimone/vflag)
- [github.com/BurntSushi/toml](https://pkg.go.dev/github.com/BurntSushi/toml)
- [github.com/goccy/go-yaml](https://pkg.go.dev/github.com/goccy/go-yaml)
- [github.com/google/uuid](https://pkg.go.dev/github.com/google/uuid)
- [github.com/klauspost/compress](https://pkg.go.dev/github.com/klauspost/compress)
- [github.com/miekg/dns](https://pkg.go.dev/github.com/miekg/dns)
- [github.com/pion/stun/v3](https://pkg.go.dev/github.com/pion/stun/v3)
- [github.com/prometheus/client_golang](https://pkg.go.dev/github.com/prometheus/client_golang)
- [github.com/prometheus/client_model](https://pkg.go.dev/github.com/prometheus/client_model)
- [github.com/prometheus/common](https://pkg.go.dev/github.com/prometheus/common)
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys)

### Python (research)

- [numpy](https://numpy.org/)
- [pandas](https://pandas.pydata.org/)
- [plotly](https://plotly.com/python/)
- [pyarrow](https://arrow.apache.org/docs/python/)
- [streamlit](https://streamlit.io/)
