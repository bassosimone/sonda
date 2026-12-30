# Design Documents

This directory contains living documents that explain the design of
sonda (what and why).

- [concepts](concepts.md): the terms that the other documents use

- [architecture](architecture.md): the roles, how they communicate,
  and what each role needs

Roles:

- [measured](measured.md): how the measure role runs measurements

- [scand](scand.md): how the scan role runs the workflows, removes old
  spans, and exports the metrics over HTTP

- [etld](etld.md): how the ETL role archives the spans and computes
  the metrics

Engines:

- [ndt](ndt.md): the ndt7 client that measure uses

Shared mechanisms:

- [config](config.md): the config file

- [control](control.md): the control socket of scan, which changes the
  workflows and serves the journal

- [events](events.md): the events that measure emits

- [gui](gui.md): the web page that `sondactl gui` shows in a GTK window

- [spool](spool.md): how the spool stores and removes spans

- [unixrpc](unixrpc.md): the RPC protocol between the roles

Platforms:

- [debian](debian.md): building, installing, and removing the Debian
  package

- [generic](generic.md): `sonda serve`, which runs all the roles in a
  single process

- [systemd](systemd.md): how Linux runs the roles with systemd
