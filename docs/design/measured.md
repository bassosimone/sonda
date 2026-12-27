---
status: living
---

# Measure

This file documents how the measure role runs measurements.

## Overview

- Measure serves two sockets: `ptnop.sock` and `ndt.sock`.

- Each request runs one measurement. The request carries everything
  the measurement needs (e.g., the address, the SNI, the timeout, and
  the spanId), so measure keeps no state between requests.

- Measure streams the events back while the measurement runs. It
  writes no files: storing the results is the job of the client.

- Measure is the only role that reaches the internet.

## Engines

- *ptnop* runs one ptnop pipeline per request: `dns-over-https`,
  `dns-over-tcp`, `dns-over-tls`, `dns-over-udp`, `http`, `https`,
  `stun`, `tcp`, or `tls`.

- ptnop emits events for every stage, including the stages after a
  failure (with `errClass` set to `ESKIP`). So each measurement maps
  to a table row with every column filled, without context from the
  caller. See `go doc github.com/bassosimone/ptnop`.

- A ptnop measurement is about a single endpoint (an address and a
  port, e.g., a DNS server or an HTTPS server), and it either
  succeeds or fails. When it needs a name resolved, a previous
  measurement resolved it, so a failure never mixes name resolution
  with what the measurement is about.

- *ndt* runs one ndt7 test per request: download, then upload. Unless
  the request sets the server, it asks the M-Lab locate service for
  servers. See [ndt](ndt.md).

- An ndt test is coarser: it may call the locate service and resolve
  the server name, so it may fail at several stages. The events tell
  which stage failed.

## Responses

- The response contains the events, optionally a body, and a trailer
  with an exit code: `0` on success, `1` when the measurement failed,
  and `2` when the request was invalid.

- The first event records the request (`sondaPtnopRunContext` or
  `sondaNdtRunContext`), so the results describe how they were
  produced.

- Every event carries the spanId of the request. ptnop events also
  carry the tags the request sets (e.g., the reflexive addresses from
  STUN).

- For the `http` and `https` pipelines, the request may ask for the
  HTTP response body, which measure sends as the response body.

## Reducing the Events

The `optimize` field of a ptnop request selects which events to keep:

- empty (the default): all the events.

- `size`: only the most important events (e.g., `connectDone`,
  `tlsHandshakeDone`, `httpRoundTripDone`).

- `speed`: like `size`, plus at most one `readDone` and one
  `writeDone` every 250 ms, and every event carrying an error. Since
  these events carry cumulative byte counts, the kept samples still
  allow computing speeds. In 2026-10, this reduced a 100 MiB download
  over HTTP/2 from about 40k events (about 500 KB compressed) to 72
  events (about 8 KB).

## Limits

- ndt serves one connection at a time, because concurrent ndt7 tests
  would compete for the bandwidth.

- ptnop serves two connections at a time by default
  (`--ptnop-max-conns`).

- The other limits are those of every `unixrpc` server.

## See Also

- [architecture](architecture.md)
- [concepts](concepts.md)
- [ndt](ndt.md)
- [spool](spool.md)
- [unixrpc](unixrpc.md)
