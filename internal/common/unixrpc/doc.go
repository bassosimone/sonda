// SPDX-License-Identifier: GPL-3.0-or-later

// Package unixrpc implements a small RPC protocol over a Unix domain socket. This protocol
// is used by sonda components to communicate across privilege boundaries.
//
// The client sends a request made of two streams: header and body. The header is expected
// to be a serialized JSON message. The body format depends on the service semantics.
//
// The server replies with a response made of three streams: events, body, and trailer. The
// events format is JSONL. The trailer is a serialized JSON message. As for the request,
// the body format is unspecified and depends on the service semantics.
//
// Each stream is a sequence of frames. A frame is a 1-byte opcode, a 2-byte big-endian
// length, and at most 4096 bytes of payload. A zero-length frame ends its stream.
//
// A connection carries one request at a time, and may carry many requests in sequence.
//
// These rules keep the two peers in sync:
//
//  1. every error causes the connection to be closed;
//  2. each peer reads the whole message before it writes, so they cannot deadlock;
//  3. the handler must read the whole request.
//
// On the server side, implement [Handler] and instantiate a [*Server] with [ListenUnix].
//
// On the client side, dial a [*ClientConn] using [DialUnix] and use [*ClientConn.Call].
package unixrpc
