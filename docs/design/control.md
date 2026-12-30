---
status: living
---

# Control

This file documents the control socket of scan: the requests that
change the workflows, and the journal.

## Overview

- Scan serves HTTP on `scand/control.sock`. HTTP, rather than
  [unixrpc](unixrpc.md), because the GUI is a web page. The clients
  are `sondactl`, its GUI (see [gui](gui.md)), and the same commands
  in `sonda`, without the GUI (see [generic](generic.md)).

- Only root and the `_sonda` group can connect (see
  [systemd](systemd.md)).

## Workflow Requests

- `POST /api/disable`, `/api/enable`, and `/api/trigger`, with body
  `{"workflow": "ndt"}`, answer `{"error": ""}`. The status is 400
  for a bad body, 404 for an unknown or invalid workflow name, and 500
  for any other error.

- Disable and enable change the state of the workflow (see [scand](scand.md)).
  Trigger adds a pending job for the workflow, unless the workflow has
  a pending or running job. Then, each
  request wakes up the scan loop, so the change takes effect at once.
  The wakeup never blocks: when one is already pending, the loop
  sees both changes at the next scan.

- `GET /api/jobs` lists the pending and running jobs, sorted by workflow,
  and then the last 16 terminated jobs, the last terminated first:
  `{"error": "", "jobs": [{"jobId", "jobState", "workflow", "startTime",
  "endTime", "jobResult"}]}`. A pending job has no `startTime`, and only a
  terminated job has `endTime` and `jobResult`: `completed`, `failed` (a
  step or the ingestion failed), or `canceled`. A completed job may contain
  failed measurements: a server that does not answer is a result. All the
  workflows share the 16 places, and a restart of scan drops the jobs.

- `GET /api/workflows` lists the workflows, sorted by name: `{"error": "",
  "workflows": [{"enabled", "lastRun", "nextRun", "workflow"}]}`. The
  times are missing when the workflow never ran.

- Trigger does not wait for the run. Its answer also contains the ID
  of the job (`jobId`) and its state (`jobState`): `running` when a
  running job serves the request, and `pending` when the workflow has
  yet to run.

- `POST /api/cancel`, with body `{"jobId": "..."}`, removes the pending
  or running job, and cancels the context of the running one. The
  status is 404 when there is no such job. The scan does not ingest a
  cancelled run. Cancel does not wake up the scan loop, and does not
  wait for the run to stop.

## Journal

- Scan keeps in memory the last 256 KiB of the events of each workflow
  that ran, of each running job and of the last 16 terminated jobs, and
  of its own logs as JSON. With `sonda serve`, the logs are those of
  all the roles.

- The events are the bytes that scan writes to the spool for the span,
  so a client reads JSON lines. All the runs of a workflow are in the
  same stream. Each run starts with an empty line, because a cancelled
  run may leave a cut line.

- `GET /api/journal?workflow=W&offset=N&wait=B` reads the bytes of a
  workflow from offset N. The logs use the empty workflow name. Without
  data to return, it waits up to 5 s, unless `wait` is false.

- With `jobId=J` instead of `workflow=W`, it reads the bytes of a job. A
  job that did not start yet has no bytes. The status is 404 for an
  unknown job, and 400 with both `jobId` and `workflow`.

- The response body is a JSON line with the metadata
  (`{"error","start","eof"}`), then the bytes from `start`. The bytes
  may cut a line at both ends. `eof` is true when a job has no more
  bytes: its steps ended, or it failed to start. It is always false for
  a workflow and for the logs.

- When `start` is larger than the requested offset, the journal
  overwrote the missing bytes. A client rebuilds the lines: it keeps
  the incomplete last line for the next response, and after a loss it
  skips the bytes until the next newline.

- Scan sleeps 200 ms before answering, to limit a client that polls in
  a loop. This is not part of the contract.

- The journal is a best-effort view: lines may be lost, and ptnop
  measurements drop some events before writing them to the spool. A
  client may rely on EOF and the loss signal, but results come from the
  spool and the metrics.

Rejected alternatives:

- Metadata in HTTP headers: a web page with a custom scheme has an
  opaque origin, so CORS may hide custom headers.

- Data as a JSON string: invalid UTF-8 at the cut points would become
  U+FFFD.

- HTTP `Range`: it cannot express an empty range.

- Offsets as times: ptnop events have no top-level time, and times are
  not unique.

## See Also

- [architecture](architecture.md)
- [scand](scand.md)
- `sondactl(1)`
