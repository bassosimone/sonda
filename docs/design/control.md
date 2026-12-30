---
status: living
---

# Control

This file documents the control socket of scan: the requests that
change the workflows, and the journal.

## Overview

- Scan serves HTTP on `scand/control.sock`. HTTP, rather than
  [unixrpc](unixrpc.md), because a future web client (e.g., a GNOME
  GUI) needs HTTP anyway. `sondactl` is the only client today.

- Only root and the `_sonda` group can connect (see
  [systemd](systemd.md)).

## Workflow Requests

- `POST /api/disable`, `/api/enable`, and `/api/trigger`, with body
  `{"workflow": "ndt.yml"}`, answer `{"error": ""}`. The status is 400
  for a bad body, 404 for an unknown or invalid workflow name, and 500
  for any other error.

- Disable and enable create or remove a marker (see [scand](scand.md)).
  Trigger adds a pending job for the workflow, unless the workflow has
  a pending job or a running job that is not cancelled. Then, each
  request wakes up the scan loop, so the change takes effect at once.
  The wakeup never blocks: when one is already pending, the loop
  sees both changes at the next scan.

- `GET /api/jobs` lists the pending and running jobs, sorted by workflow:
  `{"error": "", "jobs": [{"jobId", "jobState", "workflow"}]}`.

- Trigger does not wait for the run. Its answer also contains the ID
  of the job (`jobId`) and its state (`jobState`): `running` when a
  running job serves the request, and `pending` when the workflow has
  yet to run.

- `POST /api/cancel`, with body `{"jobId": "..."}`, removes the pending
  job, or cancels the context of the running one. The status is 404
  when there is no such pending or running job. The scan does not
  ingest a cancelled run. Cancel does not wake up the scan loop, and
  does not wait for the run to stop.

## Journal

- Scan keeps in memory the events of the last 16 workflow runs, of any
  workflow, and its own logs as JSON. Each run, and the logs, keep the
  last 256 KiB. With `sonda serve`, the logs are those of all the
  roles.

- The events are the bytes that scan writes to the spool for the span,
  so a client reads JSON lines. A run reaches EOF when its steps end,
  before the ingestion into ETL.

- Each run has a sequence number (`seq`), global across workflows. The
  logs use the empty workflow name and seq 0, and never reach EOF.

- `GET /api/journal?workflow=W&seq=S&offset=N&wait=B` reads the bytes
  of a run from offset N. Without seq, it reads the newest run of the
  workflow. Without data to return, it waits up to 5 s, unless `wait`
  is false.

- The response body is a JSON line with the metadata
  (`{"error","seq","start","eof"}`), then the bytes from `start`. The
  bytes may cut a line at both ends.

- When `start` is larger than the requested offset, the journal
  overwrote the missing bytes. A client rebuilds the lines: it keeps
  the incomplete last line for the next response, and after a loss it
  skips the bytes until the next newline.

- Scan sleeps 200 ms before answering, to limit a client that polls in
  a loop. This is not part of the contract.

- The journal is a best-effort view: lines may be lost, and ptnop
  measurements drop some events before writing them to the spool. A
  client may rely on seq, EOF, and the loss signal, but results come
  from the spool and the metrics.

Rejected alternatives:

- Metadata in HTTP headers: a web page with a custom scheme has an
  opaque origin, so CORS may hide custom headers.

- Data as a JSON string: invalid UTF-8 at the cut points would become
  U+FFFD.

- HTTP `Range`: it cannot express an empty range.

- Offsets as times: ptnop events have no top-level time, and times are
  not unique.

## Known Limitations

- A client cannot learn when a triggered run starts: right after a
  trigger, the newest run may be the previous one.

- A client following a workflow misses a run when two runs start
  between two checks, and cannot detect it, because seq is global.

## See Also

- [architecture](architecture.md)
- [scand](scand.md)
- `sondactl(1)`
