---
status: living
---

# Unix RPC

This file documents the RPC protocol that the roles use over Unix
domain sockets.

## Overview

- A client sends a request and the server sends back a response. A
  connection carries one request at a time, and may carry many
  requests in sequence.

- A request contains two streams: a header (JSON) and a body.

- A response contains three streams: events (JSONL), a body, and a
  trailer (JSON).

- `unixrpc` only provides the mechanism. Each service defines what its
  header, body, and trailer mean (e.g., `ptnoprpc`, `ingestrpc`).

- See `internal/common/unixrpc/doc.go` for the wire format.

## Why Several Streams

- A measurement produces events while it runs, and may also produce a
  body (e.g., an HTTP response body). Its final result (e.g., the exit
  code) is distinct from both.

- With several streams in the same response, the client receives the
  events while the measurement runs, so it can show progress, and
  measure does not need to write anything to the file system.

- So measure can work like the network process of a browser: isolated,
  and talking to its controller only through a socket.

- The idea comes from SSH, where a single command invocation carries
  several streams (stdout, stderr, and the exit code).

## Model

- Each stream is a sequence of small frames, ended by an empty frame.

- The protocol is half-duplex: the request is sent completely before
  the response starts.

- Within a request or a response, frames of different streams may
  interleave, so the server can write events and body as they come.

- Every error closes the connection, so the peers never have to
  resynchronize.

## Server Limits

Every server applies these limits, which a service may override:

- At most `MaxConns` connections (default: 2). Above the limit, the
  server accepts the connection and closes it at once, like systemd
  does.

- A connection waiting for the next request is closed after 60
  seconds.

- Reading a request may take at most 15 seconds, and each write at
  most 5 seconds.

- The server logs the peer credentials (UID, GID, PID) of each
  connection. sonda reads them only on Linux for now; elsewhere they
  are `-1`.

## Rejected Alternatives

- One RPC implementation per service: each new service would need
  its own code.

- Using SSH directly: a stretch for this purpose; we kept its idea of
  several streams per invocation.

## See Also

- [architecture](architecture.md)
- [measured](measured.md)
