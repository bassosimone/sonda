# Building

This file explains how to build sonda from a source checkout. See
[debian](../design/debian.md) for how the package is built and why.

## Prerequisites

- You can build on any system that supports Go. Right now, the
  development environment assumes Linux.

- Go, at the version that `go.mod` requires (or newer). See
  https://go.dev/doc/install.

- GNU make, `git`, and, for the Debian package, `lintian`. On Debian
  and Ubuntu:

  ```sh
  sudo apt install git lintian make
  ```

- The other tools that the package build uses (e.g., `dpkg-deb` and
  `gzip`) are part of every Debian system.

## Building the Binaries

```sh
make
```

- This builds the binaries (see Generated Binaries below).

- `make clean` removes them.

## Generated Binaries

Binaries suitable for running sonda on Unix systems (they assume
some form of privilege separation and sandboxing, such as the
one provided by `systemd`):

- `./dist/systemd/usr/libexec/sonda/sonda-etld`

- `./dist/systemd/usr/libexec/sonda/sonda-measured`

- `./dist/systemd/usr/libexec/sonda/sonda-scand`

- `./dist/systemd/usr/libexec/sonda/sondactl`

Generic binary that should work on any system (same functionality
but without privilege separation, and it assumes an unprivileged
user context):

- `./sonda`

## Building the Debian Package

```sh
./scripts/makedeb.bash
```

- This writes `sonda_<version>_<arch>.deb` into the top-level
  directory, and then runs `lintian` on it.

- The version comes from `git describe --tags`, so the checkout needs
  the tags (e.g., a shallow clone without tags fails).

- The script uses the Go architecture name (`go env GOARCH`) as the
  Debian architecture name, which is correct only for `amd64` and
  `arm64`.
