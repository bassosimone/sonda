---
status: living
---

# Scan

This file documents how the scan role runs the workflows, removes old
spans, and exports the metrics over HTTP.

## Overview

- Scan runs a loop: it runs the due workflows (a scan), then waits
  until the earliest next run.

- For each workflow step, scan asks measure to run the measurements
  and writes the results to the spool.

- After each workflow, scan asks ETL to ingest the new spans into the
  ETL pipelines that the workflow lists among its triggers. The
  default workflows trigger only `prom`, so archiving is opt-in.

- Scan also removes old spans from the spool (see [spool](spool.md)),
  and may serve the metrics over HTTP.

- Scan serves control requests and a journal of the runs (see
  [control](control.md)).

## Workflows

- Scan reads the `*.yml` files of two directories: the defaults in
  `/usr/share/sonda/workflows` and the administrator's ones in
  `/etc/sonda/workflows` (Linux paths). A file in the second directory
  replaces the default with the same name. See `sonda-workflow(5)` for
  the format.

- Workflows are disabled by default, so sonda only measures what the
  user chose to measure.

- A workflow runs at the next scan, also when it is disabled or not
  due, when it has a pending job (see [control](control.md)). Scan removes
  the job when the run ends.

- Scan keeps the state of each workflow (enabled, last run, and next
  run) in its own file in the state directory (e.g.,
  `/var/lib/sonda/scan/state/ndt`). It is separate from the
  workflow files, so that the control requests can change it (see
  [control](control.md)).

- A missing or corrupt state file means that the workflow is disabled
  and never ran.

- The format follows GitHub Actions: each step names an action (`run`)
  and its parameters (`with`). The steps are explicit, so the file
  says exactly what happens.

- Scan reads the files again at each scan, so a change applies at the
  next scan. A file that cannot be loaded is skipped with a warning.

- The steps of a workflow run in order, and a failed step does not
  stop the following ones. A step with an unknown action is skipped
  with a warning, so a workflow written for a newer version still
  runs its other steps on an older one.

- A step may set tags for the following steps of the same workflow:
  for example, `stun` sets the reflexive addresses, which the
  following ptnop measurements carry in their events.

- Likewise, `stun` records whether the host reaches the internet over
  IPv6. When it does not, the following steps skip AAAA lookups, so
  the workflow does not measure IPv6 addresses that would fail anyway.
  Before `stun` runs, or when it fails, the steps look up both A and
  AAAA.

- The actions resolve server names through `dns-over-udp`
  measurements to the resolvers in `scan.dns.resolvers` (by default,
  only `8.8.8.8:53`), not through the resolver of the host, so the
  addresses they measure do not depend on the host configuration.

- They try the resolvers in order, and use the next one only when the
  previous one returns no address. Each attempt is a measurement, so
  the spool shows which resolver failed and which one we used.

## Scheduling

- Each workflow has a cadence (e.g., `@frequent`, about every five
  minutes, or `@daily`).

- The delay before the next run is drawn from an exponential
  distribution whose mean is the cadence, limited to between 10% and
  250% of the mean. Random delays spread the measurements in time,
  which a fixed period would not do.

- Scan computes the next run both when a workflow starts and when it
  ends, so the time a workflow takes does not shorten the delay.

- Scan stores the state before starting a workflow, so a crash during
  a workflow does not make it run again at once.

- When a scan cannot run (e.g., measure is not running), scan retries
  after one minute.

## Metrics over HTTP

- When `metrics.http.address` is set (it is empty by default), scan
  serves `/metrics` over HTTP, for Prometheus, which cannot fetch
  metrics from a Unix socket.

- At each request, scan fetches the metrics from ETL.

- Scan rejects requests whose `Host` header does not name the loopback
  interface, so that a DNS rebinding attack does not let a web page
  read the metrics.

## Known Limitations

- A workflow cannot choose its resolvers: they come from the config
  file.

- Each lookup starts from the first resolver. When it does not respond,
  each name takes up to 10 seconds more (5 for A and 5 for AAAA).

- On a host without IPv6, each `stun` step still measures the IPv6
  addresses of its server, which fail, because IPv6 support is only
  known after `stun` runs, and only for the rest of that workflow.

- Exponential delays approximate the PASTA property of Poisson
  sampling, but limiting them to between 10% and 250% of the mean
  biases the distribution: the actual mean is about 92% of the cadence.

## See Also

- [architecture](architecture.md)
- [concepts](concepts.md)
- [control](control.md)
- [spool](spool.md)
- [unixrpc](unixrpc.md)
