---
status: living
---

# ndt

This file documents the ndt7 client that the measure role uses.

## Overview

- The client lives in `internal/ndt`: `ndtguts` implements the ndt7
  protocol, and `ndtarchival` defines the result format.

- `ndtguts` is a newer ndt7 implementation. It emits an event for
  every stage of the test (e.g., the dial, the TLS handshake, the
  WebSocket upgrade, and each measurement), and its server selection
  is flexible.

- `ndtguts` is experimental, and it may become its own repository
  (`github.com/bassosimone/ndtguts`). If it moves, its internals are
  documented there, and this file keeps only how sonda uses it.

## Server Selection

- Without an address, the client asks the locate service. The request
  may select the locate service (production, staging, sandbox, or a
  custom hostname) and restrict the servers (by country, machine
  type, organization, or site).

- With an address, the client skips locate and tests that server. The
  request may also set the port, the scheme (`ws` or `wss`), the SNI,
  and the `Host` header, and skip the TLS certificate verification.

- `sondactl debug ndt` exposes these options, so one can test a
  single server (e.g., a staging server) without changing the
  workflows.

- Each subtest dials the servers in order and uses the first one that
  it can connect to. Once a subtest has started, its failure is a
  result, and the client does not try another server.

- The upload runs even when the download fails.

## Measuring

- The request may set the TCP congestion control algorithm (e.g.,
  `bbr`). This works only on Linux, and the default is the system
  default.

- During each subtest, the client samples the bytes transferred every
  second, and sends the sample to the server.

- On Linux, the client also samples the kernel state (`TCP_INFO` and,
  with BBR, the BBR info). The interval between samples is random
  (exponential, with a mean of 250 ms), so that the samples see the
  time averages (PASTA).

## Results

- The result (`result.json` in the spool) mirrors the `NDT7Result`
  that `m-lab/ndt-server` archives, so that the existing tooling can
  process it. See
  https://github.com/m-lab/ndt-server/blob/main/data/result.go.

- As in `m-lab/ndt-server`, `Server*` fields describe the server and
  `Client*` fields describe the client, whichever side wrote the
  result.

- The result keeps both the client samples and the measurements that
  the server sends. ETL computes the speed on both sides, because the
  server measurements may arrive late or not at all.

## See Also

- [etld](etld.md)
- [events](events.md)
- [measured](measured.md)
