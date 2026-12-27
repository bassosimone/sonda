---
status: living
---

# Spool

This file documents how the spool stores spans, and how they are
removed.

## Overview

- The spool is a directory tree holding one span per measurement
  (`/var/spool/sonda` on Linux).

- The scan role writes spans and removes old ones. The ETL role only
  reads them.

- The spool is short-lived storage: the archive holds the long-term
  copy of the results.

## Layout

```
<spool>/<dataType>/<id[0:4]>/<id[4]>/<id[5]>/<id>/<entity>.gz
```

- `<id>` is the spanId. Because it is a UUIDv7, whose first 48 bits
  are a timestamp in milliseconds, the shard directories group spans
  by creation time: the first level changes about every 50 days, the
  second about every 3 days, and the third about every 4.7 hours. So
  each leaf directory holds a few hours of spans.

- A span contains named entities, each compressed with gzip:

| Data type | Entity        | Contents                                  |
|-----------|---------------|-------------------------------------------|
| `ptnop`   | `stdout.txt`  | the events                                |
| `ptnop`   | `body.bin`    | the HTTP response body, only if requested |
| `ndt`     | `stdout.txt`  | the events                                |
| `ndt`     | `result.json` | the test result                           |

- The daemons receive the spool root (`/var/spool/sonda`), never a
  data type directory: each one adds the data type itself (e.g., ETL
  reads the ptnop spans from `/var/spool/sonda/ptnop`). So removing
  old spans is a single pass over the root, which also covers data
  types added later.

- The code exposes spanIds and entity names, not paths, so that a
  different storage could implement the same interface.

## Writing a Span

- Scan creates the span with a `.tmp` suffix, writes the entities
  while measure streams the response, then renames the directory to
  its final name.

- Readers only open final names, so they never see a partial span.

- A failed measurement is still a result, so its span is published.

- When the request itself fails (e.g., wrong arguments provided
  via RPC), the `.tmp` directory stays until it is removed.

## Removing Spans

- Every hour, scan removes the spans older than `spool.gc.max-age`
  (six hours by default), including the `.tmp` ones.

- A span that is still being written is younger than `max-age`,
  unless its writer has been stuck for hours, so removal does not
  race with writing.

- The age comes from the spanId, so removal does not depend on file
  times.

- After removing spans, it also removes the shard directories that
  became empty.

- Data type directories are never removed: they are part of the
  layout.

- Spans are ingested at the end of each workflow, so six hours leave
  enough time for the ETL pipelines and for inspecting recent results
  by hand.

## Disk Usage

- We measure a span in 4 KiB blocks: its directory plus its entities,
  excluding the shard directories and the file system journal. Each
  entity is compressed with gzip, which keeps most spans within a few
  blocks.

- ptnop with `optimize=size` and no body file: at least 2 blocks (the
  directory and `stdout.txt.gz`), and in practice 2 or 3 (mean about
  2.3, maximum 3).

- ptnop without `optimize`: the span grows with the number of network
  I/O operations, each of which emits a start and a done event (about
  520 bytes of uncompressed JSON); gzip reduces this growth.

- ptnop with a body file: set `httpMaxResponseBodySize` to bound the
  body. Scanning the global citizenlab test list with a 128 KiB limit
  gave a median of 2 blocks, p90 4, p99 12, maximum 37, and mean 2.68.

- ndt: one download and upload test used 8 blocks (the directory,
  2 for `stdout.txt.gz`, 5 for `result.json.gz`): about 23 KB
  compressed and 161 KB uncompressed. This is a single sample, from
  2026-12-27.

- With the default workflows, the spool grows by about 2-6 MB per
  hour, so the default `max-age` keeps about 10-40 MB. We estimate this
  as runs per hour times spans per run times blocks per span: the
  `@frequent` workflow dominates, with about 13 runs per hour and
  about 20 spans per run (fewer without IPv6), and the range leaves a
  margin for servers with more addresses.

## See Also

- [architecture](architecture.md)
- [concepts](concepts.md)
