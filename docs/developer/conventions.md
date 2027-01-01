# Conventions

This file lists the rules that a change to sonda should follow.

## Keeping Files in Sync

- `dist/generic` holds the defaults for `sonda serve`. Keep the config
  keys (`etc/sonda/config.toml`) and the workflow steps, cadences, and
  triggers (`usr/share/sonda/workflows`) in sync with `dist/systemd`.
  Only the comments differ, because they describe a different layout.

- The directories that `serve.go` creates mirror
  `dist/systemd/usr/lib/tmpfiles.d/sonda.conf`.

- The Grafana dashboard
  (`dist/systemd/usr/share/sonda/grafana/sonda.json`) queries the
  metrics by name and label: when a change renames or removes a
  metric or a label, update the dashboard.

## Design Documents

- Before changing code, read the design documents that cover it
  (see [design](../design/README.md)). When a change alters what a
  design document says, update the document in the same change.

- Comments in code and in `dist/` refer to design documents by path
  (e.g., `docs/design/config.md`), so a search finds them when a
  document is renamed.

## Code

- Side effects (file system, network, environment, exit) go through
  `testable.Environ` (see [architecture](../design/architecture.md)).

- Emptiness checks use `len(x) <= 0` rather than `len(x) == 0`.

- Methods are not safe for concurrent use, unless their documentation
  says so.

- Validate every name that becomes part of a path before using it.

- In JavaScript, the bodies of `if`, `else`, and loops always use
  `{` and `}`, even when they are optional.

## Commit Messages

- Commit messages follow the Conventional Commits style (e.g.,
  `feat(scand): ...`, `refactor(testable): ...`, `doc: ...`), with
  `!` marking a breaking change (e.g., `fix(serve)!: ...`).
