// SPDX-License-Identifier: GPL-3.0-or-later

package controlrpc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/localhttp"
	"github.com/bassosimone/sonda/internal/scand/journal"
)

const pathJournal = "/api/journal"

// journalPollTimeout is the maximum time a journal request waits for
// new events. It must be shorter than the `localhttp` write timeout
// (30 s), otherwise the server closes the connection before we answer.
const journalPollTimeout = 5 * time.Second

// journalCalmDelay is the time every journal request sleeps before doing
// anything. It limits a client that polls in a loop to about five requests
// per second, and it collects the events written meanwhile into a single
// response. Together with [journalPollTimeout], it must stay shorter than
// the `localhttp` write timeout (30 s).
const journalCalmDelay = 200 * time.Millisecond

// journalMetadata is the first line of the journal response body.
type journalMetadata struct {
	Error string `json:"error"`
	Seq   uint64 `json:"seq"`
	Start uint64 `json:"start"`
	EOF   bool   `json:"eof"`
}

// journalRequest is the parsed query of a journal request.
type journalRequest struct {
	workflow string
	hasSeq   bool
	seq      uint64
	hasSince bool
	since    uint64
	offset   uint64
	wait     bool
}

// JournalHTTPHandler serves the events that a [*journal.State] records.
//
// Use [NewJournalHTTPHandler] to construct.
type JournalHTTPHandler struct {
	jx *journal.State
}

// NewJournalHTTPHandler creates and returns a new [*JournalHTTPHandler].
func NewJournalHTTPHandler(jx *journal.State) *JournalHTTPHandler {
	return &JournalHTTPHandler{jx}
}

// Register registers the [*JournalHTTPHandler] routes with the given [*http.ServeMux].
func (h *JournalHTTPHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+pathJournal, h.journal)
}

// journal handles `GET /api/journal?workflow=W&seq=S&since=K&offset=N&wait=B`.
//
// Without seq, it reads the newest run of the workflow. With since, it
// reads the oldest run of the workflow with sequence number >= K, and it
// answers 202 with no events when that run has not started yet (see
// [*journal.State.Since]). It is an error to pass both seq and since. Without offset,
// it reads from the start of the run. When there are no new events, it
// waits up to [journalPollTimeout] and may answer with no events. With
// a false wait (e.g., `wait=0`), it does not wait: this allows a client
// to read the events that exist and exit.
//
// The response body is a JSON line containing [journalMetadata], then the
// event bytes: JSON lines possibly cut at any byte. Thus, the client reads
// the first line, and then rebuilds the event lines across responses. On
// error, the body contains only the first line.
func (h *JournalHTTPHandler) journal(rw http.ResponseWriter, httpReq *http.Request) {
	ctx := httpReq.Context()
	logger := localhttp.ConnLogger(ctx)

	// 0. Sleep to calm down the clients. When the client goes away, there
	// is no one to answer to.
	timer := time.NewTimer(journalCalmDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return
	}

	// 1. Parse the query.
	req, err := parseJournalRequest(httpReq)
	if err != nil {
		journalError(logger, rw, http.StatusBadRequest, err.Error())
		return
	}
	logger = logger.With(slog.String("workflow", req.workflow))

	// 2. Find the run.
	var (
		buf   *journal.Buffer
		found bool
	)
	switch {
	case req.hasSince:
		var err error
		buf, err = h.jx.Since(req.workflow, req.since)
		if errors.Is(err, journal.ErrNotYetStarted) {
			// Keep this at Debug: the client polls until the run starts.
			logger.Debug("journal", slog.Int("statusCode", http.StatusAccepted))
			journalWrite(rw, http.StatusAccepted, &journalMetadata{}, nil)
			return
		}
		if err != nil {
			journalError(logger, rw, http.StatusNotFound, err.Error())
			return
		}
		found = true
	case req.hasSeq:
		buf, found = h.jx.Get(req.workflow, req.seq)
	default:
		buf, found = h.jx.Lookup(req.workflow)
	}
	if !found {
		journalError(logger, rw, http.StatusNotFound, "no such run")
		return
	}

	// 3. Read the events, waiting for new ones if needed. With a zero
	// timeout, the context is already done, so we do not wait.
	timeout := journalPollTimeout
	if !req.wait {
		timeout = 0
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	chunk, err := buf.Read(ctx, req.offset)
	if errors.Is(err, journal.ErrOffsetAfterEnd) {
		journalError(logger, rw, http.StatusBadRequest, err.Error())
		return
	}
	runtimex.PanicOnError0(err) // cannot fail: ErrOffsetAfterEnd is the only error

	// 4. Send the metadata and the events.
	meta := &journalMetadata{Seq: buf.Seq(), Start: chunk.Start, EOF: chunk.EOF}
	// Keep this at Debug: see [*journal.State.ScandWriter].
	logger.Debug(
		"journal",
		slog.Bool("eof", meta.EOF),
		slog.Uint64("seq", meta.Seq),
		slog.Int("size", len(chunk.Data)),
		slog.Uint64("start", meta.Start),
	)
	journalWrite(rw, http.StatusOK, meta, chunk.Data)
}

// parseJournalRequest parses the query of a journal request.
func parseJournalRequest(httpReq *http.Request) (*journalRequest, error) {
	query, err := url.ParseQuery(httpReq.URL.RawQuery)
	if err != nil {
		return nil, err
	}
	req := &journalRequest{workflow: query.Get("workflow"), wait: true}
	if query.Has("seq") {
		seq, err := strconv.ParseUint(query.Get("seq"), 10, 64)
		if err != nil {
			return nil, err
		}
		req.hasSeq, req.seq = true, seq
	}
	if query.Has("since") {
		since, err := strconv.ParseUint(query.Get("since"), 10, 64)
		if err != nil {
			return nil, err
		}
		req.hasSince, req.since = true, since
	}
	if req.hasSeq && req.hasSince {
		return nil, errors.New("cannot use both seq and since")
	}
	if query.Has("offset") {
		offset, err := strconv.ParseUint(query.Get("offset"), 10, 64)
		if err != nil {
			return nil, err
		}
		req.offset = offset
	}
	if query.Has("wait") {
		wait, err := strconv.ParseBool(query.Get("wait"))
		if err != nil {
			return nil, err
		}
		req.wait = wait
	}
	return req, nil
}

// journalError logs and writes a journal error response.
func journalError(logger *slog.Logger, rw http.ResponseWriter, statusCode int, errorMessage string) {
	logger.Warn("journal", slog.Int("statusCode", statusCode), slog.String("err", errorMessage))
	journalWrite(rw, statusCode, &journalMetadata{Error: errorMessage}, nil)
}

// journalWrite writes a journal response.
func journalWrite(rw http.ResponseWriter, statusCode int, meta *journalMetadata, data []byte) {
	// The body is neither JSON nor necessarily valid UTF-8. Also, the same URL
	// returns different bytes over time, so the client must not cache.
	rw.Header().Set("Content-Type", "application/octet-stream")
	rw.Header().Set("Cache-Control", "no-store")
	rw.WriteHeader(statusCode)
	rw.Write(append(runtimex.PanicOnError1(json.Marshal(meta)), '\n'))
	rw.Write(data)
}
