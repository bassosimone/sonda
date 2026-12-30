---
status: living
---

# ETL

This file documents how the ETL role archives the spans and computes
the metrics.

## Overview

- ETL serves two sockets: `ingest.sock` and `metrics.sock`.

- Each ingest request names a data type, an ETL pipeline, and a
  spanId. ETL reads the span from the spool, runs the pipeline, and
  replies when the pipeline is done.

- Each data type (`ndt`, `ptnop`) has two ETL pipelines: `archive`
  writes the archive, and `prom` updates the metrics.

- ETL only learns about spans through ingest requests, and needs no
  network.

## Archive

- The archive keeps the results after the spool has removed the spans,
  for later analysis.

- Each data type has its own directory, with one file per UTC day of
  the span creation time:

```
<archive>/<dataType>/YYYYMMDDT000000Z.jsonl
```

- The `ptnop` pipeline copies the events of each span. The `ndt`
  pipeline copies the test result. ETL copies only the lines that
  parse, without changing them.

- Archived lines are at most 512 KiB for ptnop and 4 MiB for ndt,
  below the 16 MiB default `maximum_object_size` of DuckDB's
  `read_json`, so DuckDB reads the archive with its defaults.

- ETL appends the lines of a span while holding a lock, so the lines
  of each span are contiguous in the daily file.

- ETL skips spans older than 24 hours (`--max-span-age`).

## Maintenance

At startup, and then every hour, ETL maintains each archive:

- It compresses with zstd the days that no span can be appended to
  anymore: a day is closed when it ended more than `--max-span-age`
  ago. The compressed file is `YYYYMMDDT000000Z.jsonl.zst`.

- We use zstd: in 2026-10, it compressed one day of ptnop events
  about 19x (30 MB to 1.5 MB), against about 6x for gzip on one hour
  of spans. DuckDB's `read_json` reads `.zst` files directly.

- It removes the daily files older than `archive.<dataType>.max-days`
  (default: 90 days; zero means never).

- It removes the old days even when compression fails: a likely cause
  is a full disk, and removing old days frees space.

- Compression writes a temporary file, fsyncs it, renames it, and only
  then removes the uncompressed file, so a power loss cannot lose a
  whole day.

## Failure Modes

- A full disk, a crash, or a power loss during an append may leave a
  truncated line, with the next line appended to it. ETL does not
  repair this.

- Readers of the archive should skip lines that do not parse.

- When an ingest fails, nobody retries it: the span stays in the spool
  until it is removed, but it is not archived.

## Metrics

- The `prom` pipelines update Prometheus metrics kept in memory.
  Clients fetch them in the Prometheus text format from
  `metrics.sock`.

- `sonda_ingests_total` counts the ingests by data type, pipeline, and
  result (`ok` or `error`), so it shows whether sonda does its work.

- ptnop metrics (`sonda_ptnop_*`): spans by failing stage and error,
  duration histograms per stage (only for stages that succeeded), I/O
  bytes, and average speed per connection.

- The I/O bytes are those that ptnop reads and writes on the socket,
  below TLS: they include the TLS overhead, but not the TCP/IP headers
  or the retransmissions, so they are a lower bound on the bytes on
  the wire.

- The average speed of a connection is its bytes times 8, divided by
  the time from `connectDone` to `closeStart`. This time includes the
  TLS handshake, the wait for the first byte, and any idle time, so
  the value is lower than the speed of the transfer itself.

- ptnop labels name the destination (e.g., the address, the SNI, the
  URL, the DNS query) and the reflexive addresses, so a failure can be
  attributed to a destination and to a network. The reflexive address
  labels are empty for spans that run before `stun` or when `stun`
  fails, and we keep these series, since dropping them would hide the
  workflows in which STUN failed.

- `sonda_ptnop_spans_total` also has the pipeline (e.g., `stun`) and
  the family of the destination (`ipv4` or `ipv6`), since each pipeline
  fails in its own way. Both come from the request, so they are there
  also when the connect fails.

- `sonda_ptnop_last_duration_seconds` is the duration of the last
  successful stage (e.g., `dnsExchange`) with the given labels, and
  `sonda_ptnop_last_duration_timestamp_seconds` is when it ended. The
  labels include the DNS query, because the exchange also depends on
  the time the resolver needs to find the answer. A new value replaces
  the previous one, so Prometheus only sees the last value before each
  fetch.

- `sonda_client_ip_last_seen_timestamp_seconds` is the time of the last
  STUN lookup returning each client address (IPv4 or IPv6), so it shows
  when the client changes address. It needs one sample per address.

- ndt metrics (`sonda_ndt_*`): tests by exit code, speed, minimum RTT,
  loss ratio, and timing of the measurements, per direction and per
  side (client or server). Speed, minimum RTT, and loss ratio follow
  the definitions of the M-Lab ETL.

- `sonda_ndt_last_speed_bits_per_second` is the speed of the last ndt
  subtest for each client address, direction, and side.
  `sonda_ndt_last_speed_timestamp_seconds` is when that subtest ended,
  so a query can select the new values. We keep the values of the old
  addresses until ETL restarts. `sonda_ndt_last_min_rtt_*` and
  `sonda_ndt_last_loss_ratio*` do the same for the minimum RTT and the
  loss ratio of the download.

- The ndt I/O bytes are also counted on the socket, below TLS, per
  subtest and operation. The bytes written during the download, and
  those read during the upload, are the overhead of the TLS handshake
  and of the counterflow messages.

- The ptnop and ndt I/O bytes measure how much sonda consumes, so
  they have no labels for the destination and the network.

- `sonda_disk_usage_bytes` is the disk space used by the spool and the
  archive, for each data type. ETL visits the directories every 5
  minutes, not at each fetch.

- On Linux, ETL also exports the resource usage of the sonda cgroup
  slice (`sonda_slice_*`), read at each fetch.

- It also exports the CPU time, block I/O, and memory of each unit in
  the slice (`sonda_unit_*`). The CPU time and block I/O of a unit
  restart from zero when the unit restarts, while those of the slice
  do not.

## Known Limitations

- The ptnop metrics have no workflow label, so when two workflows
  measure the same destination (e.g., a large download and a small
  probe of the same URL), their observations mix in the same series.

- The metrics reset when ETL restarts. Prometheus `rate()` and
  `increase()` handle resets.

- The metrics never forget a label set, so series for destinations
  that no longer exist accumulate until ETL restarts.

## See Also

- [architecture](architecture.md)
- [concepts](concepts.md)
- [spool](spool.md)
- [unixrpc](unixrpc.md)
