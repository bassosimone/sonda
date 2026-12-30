---
status: living
---

# Concepts

This file defines the terms that the other design documents use.

## Measurements

- an *engine* is the code that performs measurements: *ptnop* (DNS,
  STUN, HTTPS) and *ndt* (ndt7 download and upload)

- a *measurement* is one request to an engine: one ptnop pipeline
  or one ndt7 test

- a *ptnop pipeline* is the sequence of stages of a ptnop measurement
  (e.g., the TCP connect plus TLS handshake sequence)

- an *event* is one JSON log line that an engine emits during a
  measurement; every event carries the measurement's spanId

## Spool

- a *span* is the spool directory holding the results of one
  measurement within the overall spool directory

- a *spanId* identifies a span; it is a UUIDv7, so sorting
  spanIds sorts spans by creation time

- the *data type* of a span is the name of the engine that produced
  it (`ptnop` or `ndt`); it is also a directory level in the spool and
  in the archive, so the output of different engines never mixes

- the *spool* stores the spans for a short time (six hours by
  default), until the ETL pipelines have processed them

## Workflows

- a *workflow* is a YAML file listing related measurements to run
  together; see `sonda-workflow(5)`

- a workflow has a *cadence*, which sets how often it runs on
  average (e.g., `@frequent`, `@daily`)

- a workflow is a list of *steps*; each step runs an *action* (e.g.,
  `dns-over-udp`, `https`, `ndt`)

- an action performs one or more measurements: for example, `https`
  first resolves the server name, which is itself a measurement, and
  then measures each resolved address using a ptnop pipeline

- a *job* is one run of a workflow, started by the schedule or
  requested by a user (`sondactl trigger`); it is *pending*, then
  *running*, then *terminated*; at most one job per workflow is
  pending or running

- a *jobId* identifies a job; it is a UUIDv7; running the workflow
  again creates a new job

- a *scan* is one pass that runs the workflows that are due, and those
  with a pending job; the *scan role* (`sonda-scand`) runs scans, among
  other things

## ETL

- an *ETL pipeline* processes spans of one data type; each data type
  has an `archive` and a `prom` ETL pipeline

- to *ingest* a span is to run an ETL pipeline on it

- a workflow lists, under its `triggers` key, the ETL pipelines that
  ingest its spans; so a *trigger* is the name of an ETL pipeline

- the *archive* holds the results of the spans as daily files, for
  long-term analysis (the events for ptnop, the test results for
  ndt); the `archive` ETL pipelines write it

- the *metrics* are Prometheus metrics computed from the spans; the
  `prom` ETL pipelines update them, and they live in memory

## Roles

- a *role* is one of the three parts of sonda: measure, scan, and ETL
  (extract, transform, load); see [architecture](architecture.md)

- on Linux, each role is a *daemon*: `sonda-measured`, `sonda-scand`,
  and `sonda-etld`

## See Also

- [architecture.md](architecture.md)
