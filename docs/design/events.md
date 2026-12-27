---
status: living
---

# Events

This file documents the events that measure emits, how they are named,
and how they differ from the operational logs.

## Overview

- An event is one JSON line, written with `log/slog`. The `msg` field
  names the event, and the other fields carry its data.

- The events of a measurement are stored in the `stdout.txt` entity
  of its span. Every event carries the spanId.

- The ptnop events are a deliverable: the archive keeps them, and
  consumers parse them (scan, ETL, offline analysis). So their names
  and fields follow the rules below and must be stable.

- The ndt events only trace how a test ran: the deliverable is the
  test result.

## Events and Logs

- The events are data: consumers parse them, so their messages are
  identifiers (e.g., `connectDone`), and they use `JSONHandler`.

- The operational logs of the daemons are for humans: they go to
  stderr (e.g., the journal), with messages and keys readable by a
  human, and they use `TextHandler`.

- So the same `log/slog` API serves both, with a different handler.

## Common Rules

These rules apply to the events of both engines:

- *Span events*: `*Start` and `*Done` pairs around an operation (e.g.,
  `connectStart` and `connectDone`). `*Done` carries the end time
  (`t`) and, on failure, `err`.

- *Notifications*: single events reporting a result, a status, or a
  sample (e.g., `stunBindingResult` or `gotIOSample`).

- The first event records the request: `sondaPtnopRunContext` or
  `sondaNdtRunContext`.

- The events of the sonda layer around an engine (e.g., the request
  record, `sondaFailure`) have a `sonda` prefix, so they cannot
  collide with the engine events.

## ptnop

These rules apply to the ptnop events, since they are a deliverable:

- The ptnop library defines the pipeline events (e.g.,
  `tlsHandshakeDone`), which have no prefix. STUN events use a `stun`
  prefix, since they may move into ptnop in the future.

- `*Done` also carries the start time (`t0`) and, on failure, the
  error class (`errClass`).

- *Wire observations* record protocol data (e.g., `dnsQuery` and
  `dnsResponse`, with the raw DNS messages).

- Field names use JavaScript casing (`httpRequestUrl`, with acronyms
  written as words) and are unambiguous without the event name
  (`stunReflexiveAddr`, not `addr`), so a field has the same meaning
  in every event.

- When events have the same shape and consumers treat them alike, we
  use one event with a parameter: every sonda failure is
  `sondaFailure`, with an `operation` field naming what failed.

- When consumers care about one variant, we use distinct events: DNS
  records are `sondaDnsRecordsA`, `sondaDnsRecordsAAAA`, and
  `sondaDnsRecordsCNAME`, so a consumer matches on `msg` alone.

- A ptnop request may carry tags (`key=value`), which measure adds to
  every event. Scan uses them to propagate context between the steps
  of a workflow (`reflexiveAddrV4` and `reflexiveAddrV6`, from STUN).
  Tag keys follow the same rules as field names.

- Consumers parse each line into a single struct, `ptnopdata.Event`,
  which is the union of all the fields. The `msg` field tells which
  fields are meaningful. So the schema is explicit in one place,
  instead of spread over the consumers.

## ndt

- The ndt events trace a test: the subtests (`subtestStart`,
  `subtestDone`), the connection (`gotConnectionInfo`), and the
  samples (`gotIOSample`, `gotKernelSample`). Each event of a subtest
  carries the subtest name (e.g., `download`).

- The deliverable is the test result (`result.json`), in the upstream
  ndt7 format (see [ndt](ndt.md)): the ndt ETL pipelines read it, and
  the archive keeps only the result.

- So the ndt events are diagnostics internal to sonda: no consumer
  parses them, there is no union struct, and they may change freely.
  The ptnop naming rules do not apply to them.

## See Also

- [concepts](concepts.md)
- [measured](measured.md)
- [ndt](ndt.md)
- [spool](spool.md)
